package helm

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	helmrelease "helm.sh/helm/v4/pkg/release"
	releaseutil "helm.sh/helm/v4/pkg/release/v1/util"
	apiextensions "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/cli-runtime/pkg/resource"
	"sigs.k8s.io/yaml"
)

// UpdateCRDs lets install and upgrade bring the custom resource definitions of
// the cluster in line with the crds directory of the chart. Helm creates them on
// the first install and never touches them again, because the whole cluster
// shares them.
var UpdateCRDs bool

// outdatedCRD is a definition in the chart that the cluster has not, or has in
// another version.
type outdatedCRD struct {
	want *apiextensions.CustomResourceDefinition
	live *apiextensions.CustomResourceDefinition // nil if the cluster has none
}

// crdPropagation is the time for every API server to notice a changed definition.
// Until then it drops the new fields of an object without a word.
// ponytail: a fixed pause, as the API does not tell when all servers have it.
var crdPropagation = 2 * time.Second

func crdClient(cfg *action.Configuration) (clientset.Interface, error) {
	if cfg.RESTClientGetter == nil {
		return nil, errors.New("no cluster")
	}
	config, err := cfg.RESTClientGetter.ToRESTConfig()
	if err != nil {
		return nil, err
	}
	return clientset.NewForConfig(config)
}

// documents splits YAML in the order of the file. Helm returns a map.
func documents(text string) []string {
	split := releaseutil.SplitManifests(text)
	var docs []string
	for _, key := range slices.SortedFunc(maps.Keys(split), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) // manifest-2 before manifest-10
	}) {
		docs = append(docs, split[key])
	}
	return docs
}

// chartCRDs reads the crds directory of the chart and of its dependencies.
func chartCRDs(ch *chart.Chart) ([]*apiextensions.CustomResourceDefinition, error) {
	var found []*apiextensions.CustomResourceDefinition
	for _, file := range ch.CRDObjects() {
		for _, doc := range documents(string(file.File.Data)) {
			crd := &apiextensions.CustomResourceDefinition{}
			if err := yaml.Unmarshal([]byte(doc), crd); err != nil {
				return nil, fmt.Errorf("failed to read %s: %w", file.Filename, err)
			}
			if crd.Kind == "CustomResourceDefinition" && crd.APIVersion == apiextensions.SchemeGroupVersion.String() {
				found = append(found, crd)
			}
		}
	}
	return found, nil
}

// findOutdatedCRDs compares the chart with the cluster. It only reads.
func findOutdatedCRDs(ctx context.Context, client clientset.Interface, ch *chart.Chart) ([]outdatedCRD, error) {
	crds, err := chartCRDs(ch)
	if err != nil {
		return nil, err
	}
	var outdated []outdatedCRD
	for _, want := range crds {
		live, err := client.ApiextensionsV1().CustomResourceDefinitions().Get(ctx, want.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			outdated = append(outdated, outdatedCRD{want: want})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read the CRD %s: %w", want.Name, err)
		}
		keepInjectedCA(want, live)
		same, err := sameSpec(want, live)
		if err != nil {
			return nil, err
		}
		if !same {
			outdated = append(outdated, outdatedCRD{want: want, live: live})
		}
	}
	return outdated, nil
}

// keepInjectedCA keeps the certificate that a tool such as cert-manager wrote
// into the cluster. Without it, the conversion webhook of the CRD would fail.
func keepInjectedCA(want, live *apiextensions.CustomResourceDefinition) {
	a, b := want.Spec.Conversion, live.Spec.Conversion
	if a == nil || b == nil || a.Webhook == nil || b.Webhook == nil || a.Webhook.ClientConfig == nil || b.Webhook.ClientConfig == nil {
		return
	}
	if len(a.Webhook.ClientConfig.CABundle) == 0 {
		a.Webhook.ClientConfig.CABundle = b.Webhook.ClientConfig.CABundle
	}
}

// sameSpec compares two definitions after the defaults of Kubernetes are set in
// both. As JSON, because they hold values that are encoded already.
func sameSpec(a, b *apiextensions.CustomResourceDefinition) (bool, error) {
	x, err := specOf(a)
	if err != nil {
		return false, err
	}
	y, err := specOf(b)
	return reflect.DeepEqual(x, y), err
}

// applyCRDs creates and updates definitions, and waits until they can be used.
// It never deletes one, which would delete every object of that kind.
func applyCRDs(ctx context.Context, client clientset.Interface, outdated []outdatedCRD) error {
	api := client.ApiextensionsV1().CustomResourceDefinitions()
	for _, crd := range outdated {
		var err error
		if crd.live == nil {
			_, err = api.Create(ctx, crd.want, metav1.CreateOptions{FieldManager: "helm"})
		} else {
			next := crd.live.DeepCopy()
			next.Spec = crd.want.Spec
			for key, value := range crd.want.Labels {
				metav1.SetMetaDataLabel(&next.ObjectMeta, key, value)
			}
			for key, value := range crd.want.Annotations {
				metav1.SetMetaDataAnnotation(&next.ObjectMeta, key, value)
			}
			_, err = api.Update(ctx, next, metav1.UpdateOptions{FieldManager: "helm"})
		}
		if err != nil {
			return fmt.Errorf("failed to update the CRD %s: %w", crd.want.Name, err)
		}
		if err := waitForCRD(ctx, client, crd.want.Name); err != nil {
			return err
		}
		fmt.Printf("🧩 CRD %s is up to date\n", crd.want.Name)
	}
	time.Sleep(crdPropagation)
	return nil
}

func waitForCRD(ctx context.Context, client clientset.Interface, name string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		crd, err := client.ApiextensionsV1().CustomResourceDefinitions().Get(ctx, name, metav1.GetOptions{})
		if err == nil {
			for _, c := range crd.Status.Conditions {
				if c.Type == apiextensions.Established && c.Status == apiextensions.ConditionTrue {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the CRD %s was not accepted within a minute", name)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// prepareCRDs runs before an install or upgrade, and returns the definitions it
// changed. Without UpdateCRDs it only warns.
func prepareCRDs(ctx context.Context, cfg *action.Configuration, ch *chart.Chart, install bool) ([]outdatedCRD, error) {
	if len(ch.CRDObjects()) == 0 {
		return nil, nil
	}
	client, err := crdClient(cfg)
	if err != nil {
		return nil, nil // Helm reports it better
	}
	outdated, err := findOutdatedCRDs(ctx, client, ch)
	switch {
	case err != nil && UpdateCRDs:
		return nil, err
	case err != nil:
		warnCRDs(fmt.Sprintf("The CRDs of the chart could not be compared with the cluster: %v", err))
		return nil, nil
	case install:
		outdated = existing(outdated) // Helm creates the others itself
	}
	if len(outdated) == 0 {
		return nil, nil
	}
	if !UpdateCRDs {
		warnCRDs(crdWarning(crdNames(outdated)))
		return nil, nil
	}
	if err := applyCRDs(ctx, client, outdated); err != nil {
		return nil, err
	}
	if discovery, err := cfg.RESTClientGetter.ToDiscoveryClient(); err == nil && discovery != nil {
		discovery.Invalidate() // it may not know the new kinds
	}
	return outdated, nil
}

// upgradeWithCRDs upgrades a release, and before that the CRDs of its chart.
func upgradeWithCRDs(cfg *action.Configuration, client *action.Upgrade, name string, ch *chart.Chart, vals map[string]any) (helmrelease.Releaser, error) {
	updated, err := prepareCRDs(context.Background(), cfg, ch, false)
	if err != nil {
		return nil, err
	}
	upgraded, err := upgradeInTurn(cfg, client, name, ch, vals)
	if err != nil || len(updated) == 0 {
		return upgraded, err
	}
	rel, err := v1Release(upgraded)
	if err != nil {
		return nil, err
	}
	return upgraded, resendObjects(cfg, rel.Manifest, updated)
}

// resendObjects sends the objects of updated kinds in full. Helm sends only what
// differs from the last revision, so a field that the old definition dropped
// would stay lost.
func resendObjects(cfg *action.Configuration, manifest string, updated []outdatedCRD) error {
	objects, err := cfg.KubeClient.Build(strings.NewReader(objectsOf(manifest, updated)), false)
	if err != nil {
		return fmt.Errorf("failed to read the objects of the updated CRDs: %w", err)
	}
	return objects.Visit(func(info *resource.Info, err error) error {
		if err != nil {
			return err
		}
		body, err := json.Marshal(info.Object)
		if err != nil {
			return err
		}
		_, err = resource.NewHelper(info.Client, info.Mapping).WithFieldManager("helm").Patch(info.Namespace, info.Name, types.MergePatchType, body, nil)
		if err != nil {
			return fmt.Errorf("failed to send %s/%s again after its CRD was updated: %w", info.Mapping.GroupVersionKind.Kind, info.Name, err)
		}
		return nil
	})
}

// objectsOf returns the part of a manifest with objects of these definitions.
func objectsOf(manifest string, crds []outdatedCRD) string {
	var found strings.Builder
	for _, doc := range documents(manifest) {
		var object metav1.TypeMeta
		if err := yaml.Unmarshal([]byte(doc), &object); err != nil {
			continue
		}
		gvk := object.GroupVersionKind()
		if slices.ContainsFunc(crds, func(crd outdatedCRD) bool {
			return crd.want.Spec.Group == gvk.Group && crd.want.Spec.Names.Kind == gvk.Kind
		}) {
			found.WriteString("---\n" + doc + "\n")
		}
	}
	return found.String()
}

func existing(outdated []outdatedCRD) []outdatedCRD {
	var found []outdatedCRD
	for _, crd := range outdated {
		if crd.live != nil {
			found = append(found, crd)
		}
	}
	return found
}

func crdNames(outdated []outdatedCRD) []string {
	names := make([]string, 0, len(outdated))
	for _, crd := range outdated {
		names = append(names, crd.want.Name)
	}
	return names
}

func crdWarning(names []string) string {
	return fmt.Sprintf("The chart has other CRDs than the cluster: %s. Helm does not update them, and Kubernetes drops fields that a CRD does not know. "+
		"Use --update-crds, or updateCRDs: true in smurf.yaml. The whole cluster shares them.", strings.Join(names, ", "))
}

func warnCRDs(message string) { pterm.Warning.WithWriter(os.Stderr).Println(message) }

// addCRDs adds the definitions to a report: as changes if the upgrade makes
// them, and otherwise as a warning.
func (r *DiffReport) addCRDs(outdated []outdatedCRD, update bool) error {
	if !update {
		r.OutdatedCRDs = crdNames(outdated)
		return nil
	}
	changes := make([]ObjectChange, 0, len(outdated)+len(r.Changes))
	for _, crd := range outdated {
		change := ObjectChange{Kind: "CustomResourceDefinition", Name: crd.want.Name, Action: diffAdd}
		if crd.live != nil {
			change.Action = diffChange
			r.Summary.Change++
		} else {
			r.Summary.Add++
		}
		before, err := specOf(crd.live)
		if err != nil {
			return err
		}
		after, err := specOf(crd.want)
		if err != nil {
			return err
		}
		if change.text, err = objectDiff(before, after); err != nil {
			return err
		}
		if crd.live != nil {
			change.Diff = change.text
		}
		changes = append(changes, change)
	}
	r.Changes = append(changes, r.Changes...)
	r.HasChanges = len(r.Changes) > 0
	return nil
}

// specOf returns the part of a definition that is compared, with its defaults.
func specOf(crd *apiextensions.CustomResourceDefinition) (map[string]any, error) {
	if crd == nil {
		return nil, nil
	}
	crd = crd.DeepCopy()
	apiextensions.SetDefaults_CustomResourceDefinition(crd)
	apiextensions.SetDefaults_CustomResourceDefinitionSpec(&crd.Spec)
	if c := crd.Spec.Conversion; c != nil && c.Webhook != nil && c.Webhook.ClientConfig != nil && c.Webhook.ClientConfig.Service != nil {
		apiextensions.SetDefaults_ServiceReference(c.Webhook.ClientConfig.Service)
	}
	body, err := json.Marshal(map[string]any{"spec": crd.Spec})
	if err != nil {
		return nil, err
	}
	var spec map[string]any
	err = json.Unmarshal(body, &spec)
	return spec, err
}

package helm

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	apiextensions "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset/fake"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const crdText = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: NAME.example.test, labels: {from: chart}}
spec:
  group: example.test
  scope: Namespaced
  names: {kind: Toy, plural: NAME}
  conversion: {strategy: Webhook, webhook: {conversionReviewVersions: [v1], clientConfig: {service: {name: s, namespace: n}}}}
  versions: [{name: v1, served: true, storage: true, schema: {openAPIV3Schema: {type: object, properties: {FIELDS}}}}]
`

func crdYAML(name, fields string) string {
	return strings.NewReplacer("NAME", name, "FIELDS", fields).Replace(crdText)
}

func TestCRDs(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "c/Chart.yaml", "apiVersion: v2\nname: c\nversion: 0.1.0\n")
	write(t, "c/crds/all.yaml", crdYAML("same", "size: {type: integer, default: 1}")+"---\n"+
		crdYAML("old", "size: {type: integer}, color: {type: string}")+"---\n"+crdYAML("new", "size: {type: integer}"))
	ch, err := loadChartFiles("c")
	if err != nil {
		t.Fatal(err)
	}

	// As the cluster keeps them: with defaults, a status and the certificate that
	// a tool added.
	live := func(name, fields string) *apiextensions.CustomResourceDefinition {
		write(t, "live/Chart.yaml", "apiVersion: v2\nname: live\nversion: 0.1.0\n")
		write(t, "live/crds/x.yaml", crdYAML(name, fields))
		chart, err := loadChartFiles("live")
		if err != nil {
			t.Fatal(err)
		}
		crds, err := chartCRDs(chart)
		if err != nil {
			t.Fatal(err)
		}
		crd := crds[0]
		apiextensions.SetDefaults_CustomResourceDefinition(crd)
		apiextensions.SetDefaults_CustomResourceDefinitionSpec(&crd.Spec)
		crd.Spec.Conversion.Webhook.ClientConfig.CABundle = []byte("injected")
		crd.Labels = map[string]string{"from": "cluster", "team": "shop"}
		crd.Status.Conditions = []apiextensions.CustomResourceDefinitionCondition{{Type: apiextensions.Established, Status: apiextensions.ConditionTrue}}
		return crd
	}
	client := fake.NewClientset(live("same", "size: {type: integer, default: 1}"), live("old", "size: {type: integer}"))

	outdated, err := findOutdatedCRDs(t.Context(), client, ch)
	if err != nil {
		t.Fatal(err)
	}
	if got := crdNames(outdated); !slices.Equal(got, []string{"old.example.test", "new.example.test"}) {
		t.Fatalf("got %q", got)
	}
	if got := crdNames(existing(outdated)); !slices.Equal(got, []string{"old.example.test"}) {
		t.Errorf("an install has to change %q", got)
	}

	warned, updating := &DiffReport{}, &DiffReport{}
	if err := warned.addCRDs(outdated, false); err != nil || warned.HasChanges || len(warned.OutdatedCRDs) != 2 {
		t.Errorf("without the flag: %+v, %v", warned, err)
	}
	if err := updating.addCRDs(outdated, true); err != nil || updating.Summary != (DiffSummary{Add: 1, Change: 1}) || !strings.Contains(updating.Changes[0].Diff, "+") {
		t.Errorf("with the flag: %+v, %v", updating, err)
	}

	defer func(old time.Duration) { crdPropagation = old }(crdPropagation)
	crdPropagation = 0
	if err := applyCRDs(t.Context(), client, existing(outdated)); err != nil {
		t.Fatal(err)
	}
	now, err := client.ApiextensionsV1().CustomResourceDefinitions().Get(context.Background(), "old.example.test", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(now.Spec.Conversion.Webhook.ClientConfig.CABundle) != "injected" {
		t.Error("the certificate of the webhook is gone")
	}
	if now.Labels["from"] != "chart" || now.Labels["team"] != "shop" {
		t.Errorf("labels: %v", now.Labels)
	}
	if left, _ := findOutdatedCRDs(t.Context(), client, ch); len(left) != 1 {
		t.Errorf("still outdated: %q", crdNames(left))
	}

	manifest := "---\napiVersion: v1\nkind: Secret\n---\napiVersion: example.test/v1\nkind: Toy\n---\napiVersion: other.test/v1\nkind: Toy\n"
	if got := objectsOf(manifest, outdated); strings.Count(got, "kind:") != 1 || !strings.Contains(got, "example.test/v1") {
		t.Errorf("objects to send again: %q", got)
	}
}

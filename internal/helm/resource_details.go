package helm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pterm/pterm"
	release "helm.sh/helm/v4/pkg/release/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// resourceReader returns how many pods of a resource are ready, such as 1/2,
// and what else is worth knowing about it.
type resourceReader func(ctx context.Context, client kubernetes.Interface, namespace, name string) (ready, details string, err error)

func readyOf(ready, want int32) string { return fmt.Sprintf("%d/%d", ready, want) }

// resourceReaders has the kinds with more to show than their name.
var resourceReaders = map[string]resourceReader{
	"Deployment": func(ctx context.Context, client kubernetes.Interface, namespace, name string) (string, string, error) {
		dep, err := client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", "", err
		}
		return readyOf(dep.Status.ReadyReplicas, replicasOf(dep.Spec.Replicas)), "", nil
	},
	"ReplicaSet": func(ctx context.Context, client kubernetes.Interface, namespace, name string) (string, string, error) {
		set, err := client.AppsV1().ReplicaSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", "", err
		}
		return readyOf(set.Status.ReadyReplicas, replicasOf(set.Spec.Replicas)), "", nil
	},
	"StatefulSet": func(ctx context.Context, client kubernetes.Interface, namespace, name string) (string, string, error) {
		set, err := client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", "", err
		}
		return readyOf(set.Status.ReadyReplicas, replicasOf(set.Spec.Replicas)), "", nil
	},
	"DaemonSet": func(ctx context.Context, client kubernetes.Interface, namespace, name string) (string, string, error) {
		set, err := client.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", "", err
		}
		return readyOf(set.Status.NumberReady, set.Status.DesiredNumberScheduled), "", nil
	},
	"Service": func(ctx context.Context, client kubernetes.Interface, namespace, name string) (string, string, error) {
		svc, err := client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", "", err
		}
		return "", serviceDetails(svc), nil
	},
	"Ingress": func(ctx context.Context, client kubernetes.Interface, namespace, name string) (string, string, error) {
		ing, err := client.NetworkingV1().Ingresses(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", "", err
		}
		var hosts []string
		for _, rule := range ing.Spec.Rules {
			if rule.Host != "" {
				hosts = append(hosts, rule.Host)
			}
		}
		address := "no address yet"
		for _, a := range ing.Status.LoadBalancer.Ingress {
			address = a.IP + a.Hostname // one of them is set
		}
		return "", strings.Join(append(hosts, address), ", "), nil
	},
}

func serviceDetails(svc *corev1.Service) string {
	details := []string{string(svc.Spec.Type)}
	if address := getExternalIP(svc); address != none {
		details = append(details, address)
	}
	for _, p := range svc.Spec.Ports {
		port := fmt.Sprint(p.Port)
		if p.NodePort > 0 {
			port += fmt.Sprintf(":%d", p.NodePort)
		}
		details = append(details, port+"/"+string(p.Protocol))
	}
	return strings.Join(details, ", ")
}

// getExternalIP returns the address of a load balancer.
func getExternalIP(svc *corev1.Service) string {
	if svc.Spec.Type != corev1.ServiceTypeLoadBalancer {
		return none
	}
	for _, ing := range svc.Status.LoadBalancer.Ingress {
		if ing.IP != "" {
			return ing.IP
		}
		if ing.Hostname != "" {
			return ing.Hostname
		}
	}
	return "<pending>"
}

// printRelease shows a release, its resources and its pods.
func printRelease(client kubernetes.Interface, rel *release.Release) {
	fmt.Printf("\n%s  revision %d, %s, namespace %s", pterm.Bold.Sprint(rel.Name), rel.Version, rel.Info.Status, rel.Namespace)
	if rel.Chart != nil && rel.Chart.Metadata != nil {
		fmt.Printf(", chart %s %s", rel.Chart.Metadata.Name, rel.Chart.Metadata.Version)
	}
	fmt.Println()

	resources, err := parseResourcesFromManifest(rel.Manifest)
	if err != nil {
		pterm.Warning.Printfln("Could not read the resources of the release: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	table := pterm.TableData{{"KIND", "NAME", "READY", "DETAILS"}}
	for _, r := range resources {
		ready, details := "", ""
		if read := resourceReaders[r.Kind]; read != nil {
			if ready, details, err = read(ctx, client, rel.Namespace, r.Name); err != nil {
				details = err.Error()
			}
		}
		table = append(table, []string{r.Kind, r.Name, ready, details})
	}
	if len(resources) > 0 {
		fmt.Println()
		_ = pterm.DefaultTable.WithHasHeader().WithData(table).Render()
	}
	printPodStatus(rel.Namespace, rel.Name)
}

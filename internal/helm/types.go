package helm

import (
	"sync"

	"k8s.io/client-go/kubernetes"
)

// settings holds the path to the kubeconfig file.
// kubeClientset is the lazily initialized Kubernetes clientset, guarded by
// kubeClientOnce (see getKubeClient in common.go).
var (
	settings       = newSettings()
	kubeClientset  *kubernetes.Clientset
	kubeClientOnce sync.Once
	kubeClientErr  error
)

// Resource represents a Kubernetes resource.
type Resource struct {
	Kind      string
	Name      string
	Namespace string
}

// RollbackOptions holds the options for rolling back a Helm release.
type RollbackOptions struct {
	Namespace string
	Debug     bool
	Force     bool
	Timeout   int
	Wait      bool
}

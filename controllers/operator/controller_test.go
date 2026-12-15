package operator

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	networkv1alpha1 "github.com/telekom/das-schiff-network-operator/api/v1alpha1"
	"github.com/telekom/das-schiff-network-operator/pkg/reconciler/operator"
)

var errList = errors.New("list failed")

func failingListClient() (client.Client, *runtime.Scheme) {
	s := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(s))
	utilruntime.Must(networkv1alpha1.AddToScheme(s))
	c := fake.NewClientBuilder().WithScheme(s).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
				return errList
			},
		}).
		Build()
	return c, s
}

func TestConfigReconcile_ReturnsReconcileError(t *testing.T) {
	c, s := failingListClient()
	cr, err := operator.NewConfigReconciler(c, logr.Discard(), time.Minute)
	if err != nil {
		t.Fatalf("failed to create config reconciler: %v", err)
	}
	r := &ConfigReconciler{Client: c, Scheme: s, Reconciler: cr}

	_, err = r.Reconcile(context.Background(), ctrl.Request{})
	if !errors.Is(err, errList) {
		t.Fatalf("expected the reconcile error %v, got %v", errList, err)
	}
}

func TestRevisionReconcile_ReturnsReconcileError(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configPath, []byte("{}"), 0o600); err != nil {
		t.Fatalf("failed to write operator config: %v", err)
	}
	t.Setenv("OPERATOR_CONFIG", configPath)

	c, s := failingListClient()
	ncr, err := operator.NewNodeConfigReconciler(c, logr.Discard(), time.Minute, time.Minute, time.Minute, s, 1, operator.ImportModeImport)
	if err != nil {
		t.Fatalf("failed to create revision reconciler: %v", err)
	}
	r := &RevisionReconciler{Client: c, Scheme: s, Reconciler: ncr}

	_, err = r.Reconcile(context.Background(), ctrl.Request{})
	if !errors.Is(err, errList) {
		t.Fatalf("expected the reconcile error %v, got %v", errList, err)
	}
}

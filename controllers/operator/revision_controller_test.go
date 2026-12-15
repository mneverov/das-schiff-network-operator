package operator

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	networkv1alpha1 "github.com/telekom/das-schiff-network-operator/api/v1alpha1"
)

func TestMapOwnedConfigToSingleRequest(t *testing.T) {
	revisionRef := metav1.OwnerReference{APIVersion: networkv1alpha1.GroupVersion.String(), Kind: "NetworkConfigRevision", Name: "rev"}
	nodeRef := metav1.OwnerReference{APIVersion: "v1", Kind: "Node", Name: "node"}
	otherGroupRef := metav1.OwnerReference{APIVersion: "example.com/v1", Kind: "NetworkConfigRevision", Name: "rev"}

	tests := []struct {
		name string
		refs []metav1.OwnerReference
		want int
	}{
		{name: "no owner", refs: nil, want: 0},
		{name: "node owner only", refs: []metav1.OwnerReference{nodeRef}, want: 0},
		{name: "revision kind of another group", refs: []metav1.OwnerReference{otherGroupRef}, want: 0},
		{name: "revision owner", refs: []metav1.OwnerReference{revisionRef}, want: 1},
		{name: "node and revision owner", refs: []metav1.OwnerReference{nodeRef, revisionRef}, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &networkv1alpha1.NodeNetworkConfig{ObjectMeta: metav1.ObjectMeta{Name: "node", OwnerReferences: tt.refs}}
			got := mapOwnedConfigToSingleRequest(context.Background(), cfg)
			if len(got) != tt.want {
				t.Fatalf("expected %d requests, got %v", tt.want, got)
			}
			if tt.want == 1 && got[0] != (reconcile.Request{}) {
				t.Errorf("expected the empty request, got %v", got[0])
			}
		})
	}
}

func TestMapToSingleRequest(t *testing.T) {
	// Different objects map to the same request, so the work queue collapses their events.
	a := mapToSingleRequest(context.Background(), &networkv1alpha1.NetworkConfigRevision{ObjectMeta: metav1.ObjectMeta{Name: "a"}})
	b := mapToSingleRequest(context.Background(), &networkv1alpha1.NetworkConfigRevision{ObjectMeta: metav1.ObjectMeta{Name: "b"}})
	if len(a) != 1 || len(b) != 1 || a[0] != b[0] || a[0] != (reconcile.Request{}) {
		t.Fatalf("expected one empty request for each object, got %v and %v", a, b)
	}
}

func TestRevisionReconciler_SetupWithManager(t *testing.T) {
	_, s := failingListClient()
	// The manager does not contact the API server before it starts.
	mgr, err := ctrl.NewManager(&rest.Config{Host: "http://127.0.0.1:1"}, ctrl.Options{
		Scheme:  s,
		Metrics: metricsserver.Options{BindAddress: "0"},
	})
	if err != nil {
		t.Fatalf("failed to create manager: %v", err)
	}
	if err := (&RevisionReconciler{Client: mgr.GetClient(), Scheme: s}).SetupWithManager(mgr); err != nil {
		t.Fatalf("failed to set up revision controller: %v", err)
	}
}

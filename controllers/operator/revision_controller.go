/*
Copyright 2024.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package operator

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	networkv1alpha1 "github.com/telekom/das-schiff-network-operator/api/v1alpha1"
	"github.com/telekom/das-schiff-network-operator/pkg/reconciler/operator"
)

const (
	revisionRequeueTime = 1 * time.Minute
	// revisionControllerName is the name that the builder derived from For(&NetworkConfigRevision{}).
	revisionControllerName = "networkconfigrevision"
)

// NetworkConfigRevisionReconciler reconciles a NetworkConfigRevision object.
type RevisionReconciler struct {
	client.Client
	Scheme *runtime.Scheme

	Reconciler *operator.ConfigRevisionReconciler
}

//+kubebuilder:rbac:groups=core,resources=nodes,verbs=get;list;update;watch

//+kubebuilder:rbac:groups=network.t-caas.telekom.com,resources=networkconfigrevisions,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=network.t-caas.telekom.com,resources=networkconfigrevisions/status,verbs=get;update;patch
//+kubebuilder:rbac:groups=network.t-caas.telekom.com,resources=networkconfigrevisions/finalizers,verbs=update

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.14.4/pkg/reconcile
func (r *RevisionReconciler) Reconcile(ctx context.Context, _ ctrl.Request) (ctrl.Result, error) {
	_ = log.FromContext(ctx)

	if err := r.Reconciler.Reconcile(ctx); err != nil {
		return ctrl.Result{}, fmt.Errorf("revision reconciliation failed: %w", err)
	}

	return ctrl.Result{RequeueAfter: revisionRequeueTime}, nil
}

// SetupWithManager sets up the controller with the Manager.
// Every event maps to one empty request, so the work queue collapses events
// and the full reconcile runs once for a burst instead of once per object.
func (r *RevisionReconciler) SetupWithManager(mgr ctrl.Manager) error {
	err := ctrl.NewControllerManagedBy(mgr).
		// Keep the name that For(&NetworkConfigRevision{}) gave, so the controller metrics keep their label.
		Named(revisionControllerName).
		Watches(&networkv1alpha1.NetworkConfigRevision{}, handler.EnqueueRequestsFromMapFunc(mapToSingleRequest)).
		Watches(&corev1.Node{}, handler.EnqueueRequestsFromMapFunc(mapToSingleRequest)).
		Watches(&networkv1alpha1.NodeNetworkConfig{}, handler.EnqueueRequestsFromMapFunc(mapOwnedConfigToSingleRequest)).
		Complete(r)
	if err != nil {
		return fmt.Errorf("error creating controller: %w", err)
	}
	return nil
}

func mapToSingleRequest(_ context.Context, _ client.Object) []reconcile.Request {
	return []reconcile.Request{{}}
}

// mapOwnedConfigToSingleRequest enqueues the single request only for a config
// that a NetworkConfigRevision owns. It keeps the filter of the former
// Owns(&NodeNetworkConfig{}, builder.MatchEveryOwner).
func mapOwnedConfigToSingleRequest(_ context.Context, obj client.Object) []reconcile.Request {
	for _, ref := range obj.GetOwnerReferences() {
		gv, err := schema.ParseGroupVersion(ref.APIVersion)
		if err != nil {
			continue
		}
		if gv.Group == networkv1alpha1.GroupVersion.Group && ref.Kind == "NetworkConfigRevision" {
			return []reconcile.Request{{}}
		}
	}
	return nil
}

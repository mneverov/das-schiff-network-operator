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

package platform

import (
	"context"
	"fmt"

	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	nc "github.com/telekom/das-schiff-network-operator/api/v1alpha1/network-connector"
)

const (
	// ifconfigFinalizer was added by earlier versions of this controller.
	// It remains only so that objects that still carry it can be deleted.
	ifconfigFinalizer = "network-connector.sylvaproject.org/ifconfig-cleanup"
)

// InterfaceConfigReconciler removes the legacy cleanup finalizer from
// InterfaceConfigs that are being deleted. It does not write
// NodeNetplanConfigs: the intent reconciler merges the InterfaceConfig
// devices into them, so that one writer owns the whole spec.
type InterfaceConfigReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	Log    logr.Logger
}

//+kubebuilder:rbac:groups=network-connector.sylvaproject.org,resources=interfaceconfigs,verbs=get;list;watch
//+kubebuilder:rbac:groups=network-connector.sylvaproject.org,resources=interfaceconfigs/status,verbs=get;update;patch
//+kubebuilder:rbac:groups=network-connector.sylvaproject.org,resources=interfaceconfigs/finalizers,verbs=update

// Reconcile removes the legacy finalizer from a deleted InterfaceConfig.
func (r *InterfaceConfigReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	ifconfig := &nc.InterfaceConfig{}
	if err := r.Get(ctx, req.NamespacedName, ifconfig); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, fmt.Errorf("error fetching InterfaceConfig: %w", err)
	}

	if ifconfig.DeletionTimestamp.IsZero() || !controllerutil.ContainsFinalizer(ifconfig, ifconfigFinalizer) {
		return ctrl.Result{}, nil
	}

	controllerutil.RemoveFinalizer(ifconfig, ifconfigFinalizer)
	if err := r.Update(ctx, ifconfig); err != nil {
		return ctrl.Result{}, fmt.Errorf("removing finalizer from InterfaceConfig %s: %w", ifconfig.Name, err)
	}
	return ctrl.Result{}, nil
}

// SetupWithManager registers the InterfaceConfig controller.
func (r *InterfaceConfigReconciler) SetupWithManager(mgr ctrl.Manager) error {
	if err := ctrl.NewControllerManagedBy(mgr).
		Named("interfaceconfig-reconciler").
		For(&nc.InterfaceConfig{}).
		Complete(r); err != nil {
		return fmt.Errorf("error setting up interfaceconfig controller: %w", err)
	}
	return nil
}

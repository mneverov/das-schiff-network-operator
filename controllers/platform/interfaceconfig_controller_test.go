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
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	networkv1alpha1 "github.com/telekom/das-schiff-network-operator/api/v1alpha1"
	nc "github.com/telekom/das-schiff-network-operator/api/v1alpha1/network-connector"
)

const testIfcName = "ifc"

func newInterfaceConfigTestReconciler(t *testing.T, objs ...client.Object) *InterfaceConfigReconciler {
	t.Helper()
	s := newScheme()
	if err := networkv1alpha1.AddToScheme(s); err != nil {
		t.Fatalf("add scheme: %v", err)
	}
	cli := fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).Build()
	return &InterfaceConfigReconciler{Client: cli, Scheme: s}
}

func reconcileInterfaceConfig(t *testing.T, r *InterfaceConfigReconciler, name string) {
	t.Helper()
	if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: name}}); err != nil {
		t.Fatalf("reconcile failed: %v", err)
	}
}

// The intent reconciler is the only writer of NodeNetplanConfig, so this
// controller must neither create one nor add its legacy finalizer.
func TestInterfaceConfigReconcilerDoesNotWriteNodeNetplanConfig(t *testing.T) {
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1"}}
	ifc := &nc.InterfaceConfig{
		ObjectMeta: metav1.ObjectMeta{Name: testIfcName},
		Spec: nc.InterfaceConfigSpec{
			Bonds: map[string]nc.BondConfig{"bond0": {Interfaces: []string{"eth0"}}},
		},
	}
	r := newInterfaceConfigTestReconciler(t, node, ifc)

	reconcileInterfaceConfig(t, r, testIfcName)

	err := r.Get(context.Background(), client.ObjectKey{Name: "n1"}, &networkv1alpha1.NodeNetplanConfig{})
	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected no NodeNetplanConfig, got err=%v", err)
	}
	got := &nc.InterfaceConfig{}
	if err := r.Get(context.Background(), client.ObjectKey{Name: testIfcName}, got); err != nil {
		t.Fatalf("get InterfaceConfig: %v", err)
	}
	if len(got.Finalizers) != 0 {
		t.Errorf("expected no finalizers, got %v", got.Finalizers)
	}
}

// An InterfaceConfig that still carries the legacy finalizer must be
// deletable, and its deletion must not delete the NodeNetplanConfig: that
// object also carries the VLANs of the intent reconciler.
func TestInterfaceConfigReconcilerRemovesLegacyFinalizer(t *testing.T) {
	now := metav1.Now()
	ifc := &nc.InterfaceConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:              testIfcName,
			Finalizers:        []string{ifconfigFinalizer},
			DeletionTimestamp: &now,
		},
	}
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1"}}
	npc := &networkv1alpha1.NodeNetplanConfig{ObjectMeta: metav1.ObjectMeta{Name: "n1"}}
	r := newInterfaceConfigTestReconciler(t, ifc, node, npc)

	reconcileInterfaceConfig(t, r, testIfcName)

	err := r.Get(context.Background(), client.ObjectKey{Name: testIfcName}, &nc.InterfaceConfig{})
	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected InterfaceConfig to be gone after finalizer removal, got err=%v", err)
	}
	if err := r.Get(context.Background(), client.ObjectKey{Name: "n1"}, &networkv1alpha1.NodeNetplanConfig{}); err != nil {
		t.Fatalf("expected NodeNetplanConfig to remain: %v", err)
	}
}

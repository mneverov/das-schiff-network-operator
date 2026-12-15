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

package intent

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	networkv1alpha1 "github.com/telekom/das-schiff-network-operator/api/v1alpha1"
	nc "github.com/telekom/das-schiff-network-operator/api/v1alpha1/network-connector"
	"github.com/telekom/das-schiff-network-operator/pkg/reconciler/operator"
)

// newGateReconciler returns a reconciler with its own rollout state.
func newGateReconciler(t *testing.T, maxUpdating int) *Reconciler {
	t.Helper()
	r, err := NewReconciler(k8sClient, logf.Log.WithName("test-gate"), 60*time.Second, maxUpdating, testNamespace)
	require.NoError(t, err)
	return r
}

// createReadyNode creates a node with the condition Ready=True.
func createReadyNode(t *testing.T, ctx context.Context, name string) {
	t.Helper()
	createNode(t, ctx, name, nil)
	node := &corev1.Node{}
	require.NoError(t, k8sClient.Get(ctx, client.ObjectKey{Name: name}, node))
	node.Status.Conditions = []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}
	require.NoError(t, k8sClient.Status().Update(ctx, node))
	t.Cleanup(func() { //nolint:contextcheck // cleanup runs outside test context
		_ = k8sClient.Delete(context.Background(), &networkv1alpha1.NodeNetworkConfig{ObjectMeta: metav1.ObjectMeta{Name: name}})
		_ = k8sClient.Delete(context.Background(), &networkv1alpha1.NodeNetplanConfig{ObjectMeta: metav1.ObjectMeta{Name: name}})
	})
}

// createGateIntent creates an L2A that applies to all nodes and returns its Network.
func createGateIntent(t *testing.T, ctx context.Context, prefix string, vlan, vni int32) *nc.Network {
	t.Helper()
	net := makeNetwork(prefix+"-net", vlan, vni, "10.251.0.0/24", "")
	createObj(t, ctx, makeVRF(prefix+"-vrf", prefix+"v", vni+1000, "65188:3000"))
	createObj(t, ctx, net)
	const gateLabel = "rollout-gate"
	createObj(t, ctx, makeDestination(prefix+"-dest", prefix+"-vrf", map[string]string{gateLabel: prefix}, []string{"10.103.0.0/16"}))
	createObj(t, ctx, makeL2A(prefix+"-l2a", prefix+"-net", &metav1.LabelSelector{MatchLabels: map[string]string{gateLabel: prefix}}, nil))
	return net
}

// changeGateIntent changes the Network CIDR so every node gets a new revision.
func changeGateIntent(t *testing.T, ctx context.Context, net *nc.Network, cidr string) {
	t.Helper()
	require.NoError(t, k8sClient.Get(ctx, client.ObjectKeyFromObject(net), net))
	net.Spec.IPv4 = &nc.IPNetwork{CIDR: cidr}
	require.NoError(t, k8sClient.Update(ctx, net))
}

// getNNCOrNil returns the node's NNC, or nil when it does not exist.
func getNNCOrNil(t *testing.T, ctx context.Context, name string) *networkv1alpha1.NodeNetworkConfig {
	t.Helper()
	nnc := &networkv1alpha1.NodeNetworkConfig{}
	err := k8sClient.Get(ctx, client.ObjectKey{Name: name}, nnc)
	if apierrors.IsNotFound(err) {
		return nil
	}
	require.NoError(t, err)
	return nnc
}

// setAgentStatus writes the status an agent writes when it finishes the current spec.
func setAgentStatus(t *testing.T, ctx context.Context, name, status string) {
	t.Helper()
	nnc := getNNCOrNil(t, ctx, name)
	require.NotNil(t, nnc, "NNC %s must exist", name)
	nnc.Status.ConfigStatus = status
	nnc.Status.LastUpdate = metav1.Now()
	nnc.Status.LastAppliedRevision = nnc.Spec.Revision
	nnc.Status.LastAppliedConfigHash = nnc.Spec.ConfigHash
	if status == operator.StatusProvisioned {
		nnc.Status.LastSuccessfulRevision = nnc.Spec.Revision
		nnc.Status.LastSuccessfulConfigHash = nnc.Spec.ConfigHash
	} else {
		nnc.Status.ErrorMessage = "test failure"
	}
	require.NoError(t, k8sClient.Status().Update(ctx, nnc))
}

func TestRolloutGateMaxUpdating(t *testing.T) {
	ctx := context.Background()
	nodes := []string{"gate-max-a", "gate-max-b", "gate-max-c"}
	for _, n := range nodes {
		createReadyNode(t, ctx, n)
	}
	createGateIntent(t, ctx, "gmax", 560, 4600001)
	r := newGateReconciler(t, 1)

	// Pass 1 writes the first node only. The netplan waits with the NNC.
	require.NoError(t, r.ReconcileDebounced(ctx))
	require.NotNil(t, getNNCOrNil(t, ctx, nodes[0]))
	require.Nil(t, getNNCOrNil(t, ctx, nodes[1]), "max-updating=1 must defer the second node")
	require.Nil(t, getNNCOrNil(t, ctx, nodes[2]), "max-updating=1 must defer the third node")
	npc := &networkv1alpha1.NodeNetplanConfig{}
	require.True(t, apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKey{Name: nodes[1]}, npc)),
		"a deferred node must not get its NodeNetplanConfig")

	// A pass while the first node updates writes nothing new.
	require.NoError(t, r.ReconcileDebounced(ctx))
	require.Nil(t, getNNCOrNil(t, ctx, nodes[1]), "an updating node must hold the only slot")

	// The first node finishes; the next pass writes the second node.
	setAgentStatus(t, ctx, nodes[0], operator.StatusProvisioned)
	require.NoError(t, r.ReconcileDebounced(ctx))
	require.NotNil(t, getNNCOrNil(t, ctx, nodes[1]))
	require.Nil(t, getNNCOrNil(t, ctx, nodes[2]))

	setAgentStatus(t, ctx, nodes[1], operator.StatusProvisioned)
	require.NoError(t, r.ReconcileDebounced(ctx))
	require.NotNil(t, getNNCOrNil(t, ctx, nodes[2]))
}

func TestRolloutGateStopsOnInvalidAndResumesOnNewIntent(t *testing.T) {
	ctx := context.Background()
	nodes := []string{"gate-inv-a", "gate-inv-b"}
	for _, n := range nodes {
		createReadyNode(t, ctx, n)
	}
	net := createGateIntent(t, ctx, "ginv", 570, 4700001)
	r := newGateReconciler(t, 1)

	require.NoError(t, r.ReconcileDebounced(ctx))
	first := getNNCOrNil(t, ctx, nodes[0])
	require.NotNil(t, first)
	require.Nil(t, getNNCOrNil(t, ctx, nodes[1]))

	// The first node rejects its config. The slot is free, but the rollout stops.
	setAgentStatus(t, ctx, nodes[0], operator.StatusInvalid)
	require.NoError(t, r.ReconcileDebounced(ctx))
	require.Nil(t, getNNCOrNil(t, ctx, nodes[1]), "an invalid desired config must stop the rollout")
	require.NoError(t, r.ReconcileDebounced(ctx))
	require.Nil(t, getNNCOrNil(t, ctx, nodes[1]), "the stop must hold until the desired config changes")

	// A new intent gives the failed node a new revision and releases the stop.
	changeGateIntent(t, ctx, net, "10.251.1.0/24")
	require.NoError(t, r.ReconcileDebounced(ctx))
	retried := getNNCOrNil(t, ctx, nodes[0])
	require.NotNil(t, retried)
	require.NotEqual(t, first.Spec.Revision, retried.Spec.Revision, "the failed node must get the new intent")
	require.Nil(t, getNNCOrNil(t, ctx, nodes[1]), "max-updating=1 still applies after the release")

	setAgentStatus(t, ctx, nodes[0], operator.StatusProvisioned)
	require.NoError(t, r.ReconcileDebounced(ctx))
	require.NotNil(t, getNNCOrNil(t, ctx, nodes[1]))
}

func TestRolloutGateMaxUpdatingAboveNodeCount(t *testing.T) {
	ctx := context.Background()
	nodes := []string{"gate-all-a", "gate-all-b", "gate-all-c"}
	for _, n := range nodes {
		createReadyNode(t, ctx, n)
	}
	net := createGateIntent(t, ctx, "gall", 580, 4800001)
	r := newGateReconciler(t, 10)

	require.NoError(t, r.ReconcileDebounced(ctx))
	revisions := map[string]string{}
	for _, n := range nodes {
		nnc := getNNCOrNil(t, ctx, n)
		require.NotNil(t, nnc, "one pass must write every node")
		revisions[n] = nnc.Spec.Revision
	}

	// An update reaches every node in one pass while they still update.
	changeGateIntent(t, ctx, net, "10.251.2.0/24")
	require.NoError(t, r.ReconcileDebounced(ctx))
	for _, n := range nodes {
		require.NotEqual(t, revisions[n], getNNCOrNil(t, ctx, n).Spec.Revision, "node %s must get the update", n)
	}
}

func TestRolloutGateIgnoresNotReadyNodes(t *testing.T) {
	ctx := context.Background()
	ready := []string{"gate-nr-a", "gate-nr-b"}
	for _, n := range ready {
		createReadyNode(t, ctx, n)
	}
	// A NotReady node neither holds a slot nor waits for one.
	notReady := "gate-nr-0"
	createNode(t, ctx, notReady, nil)
	t.Cleanup(func() { //nolint:contextcheck // cleanup runs outside test context
		_ = k8sClient.Delete(context.Background(), &networkv1alpha1.NodeNetworkConfig{ObjectMeta: metav1.ObjectMeta{Name: notReady}})
		_ = k8sClient.Delete(context.Background(), &networkv1alpha1.NodeNetplanConfig{ObjectMeta: metav1.ObjectMeta{Name: notReady}})
	})
	createGateIntent(t, ctx, "gnr", 590, 4900001)
	r := newGateReconciler(t, 1)

	require.NoError(t, r.ReconcileDebounced(ctx))
	require.NotNil(t, getNNCOrNil(t, ctx, notReady), "a NotReady node is written outside the budget")
	require.NotNil(t, getNNCOrNil(t, ctx, ready[0]), "the NotReady node must not take the slot")
	require.Nil(t, getNNCOrNil(t, ctx, ready[1]))
}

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
	"encoding/json"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	nc "github.com/telekom/das-schiff-network-operator/api/v1alpha1/network-connector"
	"github.com/telekom/das-schiff-network-operator/pkg/network/netplan"
)

func TestBuildNetplanEthernets(t *testing.T) {
	ethernets := map[string]nc.EthernetConfig{
		"eno1": {Mtu: ptr(int32(9000))},
		"eno2": {VirtualFunctionCount: ptr(int32(8))},
		"eno3": {Mtu: ptr(int32(1500)), VirtualFunctionCount: ptr(int32(4))},
	}

	result, err := buildNetplanEthernets(ethernets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 3 {
		t.Fatalf("expected 3 devices, got %d", len(result))
	}

	// Check eno1 — MTU only.
	var eno1 map[string]interface{}
	if err := json.Unmarshal(result["eno1"].Raw, &eno1); err != nil {
		t.Fatalf("unmarshal eno1: %v", err)
	}
	if eno1["mtu"] != float64(9000) {
		t.Errorf("eno1 mtu: expected 9000, got %v", eno1["mtu"])
	}

	// Check eno2 — VF count only.
	var eno2 map[string]interface{}
	if err := json.Unmarshal(result["eno2"].Raw, &eno2); err != nil {
		t.Fatalf("unmarshal eno2: %v", err)
	}
	if eno2["virtual-function-count"] != float64(8) {
		t.Errorf("eno2 vf-count: expected 8, got %v", eno2["virtual-function-count"])
	}
}

func TestBuildNetplanEthernets_Empty(t *testing.T) {
	result, err := buildNetplanEthernets(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != nil {
		t.Errorf("expected nil, got %v", result)
	}
}

func TestBuildNetplanBonds(t *testing.T) {
	bonds := map[string]nc.BondConfig{
		"bond0": {
			Interfaces: []string{"eno1", "eno2"},
			Mtu:        ptr(int32(9000)),
			Parameters: &nc.BondParameters{
				Mode:               "802.3ad",
				LacpRate:           ptr("fast"),
				TransmitHashPolicy: ptr("layer3+4"),
				MiiMonitorInterval: ptr(int32(100)),
			},
		},
	}

	result, err := buildNetplanBonds(bonds)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 device, got %d", len(result))
	}

	var bond0 map[string]interface{}
	if err := json.Unmarshal(result["bond0"].Raw, &bond0); err != nil {
		t.Fatalf("unmarshal bond0: %v", err)
	}

	if bond0["mtu"] != float64(9000) {
		t.Errorf("bond0 mtu: expected 9000, got %v", bond0["mtu"])
	}

	ifaces, ok := bond0["interfaces"].([]interface{})
	if !ok || len(ifaces) != 2 {
		t.Fatalf("bond0 interfaces: expected 2, got %v", bond0["interfaces"])
	}
	if ifaces[0] != "eno1" || ifaces[1] != "eno2" {
		t.Errorf("bond0 interfaces: expected [eno1, eno2], got %v", ifaces)
	}

	params, ok := bond0["parameters"].(map[string]interface{})
	if !ok {
		t.Fatalf("bond0 parameters: expected map, got %T", bond0["parameters"])
	}
	if params["mode"] != "802.3ad" {
		t.Errorf("bond0 mode: expected 802.3ad, got %v", params["mode"])
	}
	if params["lacp-rate"] != "fast" {
		t.Errorf("bond0 lacp-rate: expected fast, got %v", params["lacp-rate"])
	}
	if params["transmit-hash-policy"] != "layer3+4" {
		t.Errorf("bond0 transmit-hash-policy: expected layer3+4, got %v", params["transmit-hash-policy"])
	}
	if params["mii-monitor-interval"] != float64(100) {
		t.Errorf("bond0 mii-monitor-interval: expected 100, got %v", params["mii-monitor-interval"])
	}
}

func TestBuildNetplanBonds_NoParameters(t *testing.T) {
	bonds := map[string]nc.BondConfig{
		"bond0": {
			Interfaces: []string{"eno1"},
		},
	}

	result, err := buildNetplanBonds(bonds)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var bond0 map[string]interface{}
	if err := json.Unmarshal(result["bond0"].Raw, &bond0); err != nil {
		t.Fatalf("unmarshal bond0: %v", err)
	}

	if _, hasParams := bond0["parameters"]; hasParams {
		t.Error("bond0 should not have parameters when nil")
	}
}

func makeInterfaceConfig(name string, nodeLabels map[string]string, ethernets map[string]nc.EthernetConfig, bonds map[string]nc.BondConfig) nc.InterfaceConfig {
	return nc.InterfaceConfig{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: nc.InterfaceConfigSpec{
			NodeSelector: metav1.LabelSelector{MatchLabels: nodeLabels},
			Ethernets:    ethernets,
			Bonds:        bonds,
		},
	}
}

func deviceMap(t *testing.T, dev netplan.Device) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(dev.Raw, &m))
	return m
}

func TestMergeInterfaceConfigs(t *testing.T) {
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1", Labels: map[string]string{"role": "worker"}}}

	t.Run("selector decides which nodes receive the devices", func(t *testing.T) {
		compiled, err := compileInterfaceConfigs([]nc.InterfaceConfig{
			makeInterfaceConfig("all", nil, map[string]nc.EthernetConfig{"eth0": {}}, nil),
			makeInterfaceConfig("workers", map[string]string{"role": "worker"}, nil,
				map[string]nc.BondConfig{"bond0": {Interfaces: []string{"eth0"}}}),
			makeInterfaceConfig("cp", map[string]string{"role": "control-plane"},
				map[string]nc.EthernetConfig{"eth9": {}}, nil),
		})
		require.NoError(t, err)

		state := netplan.NewEmptyState()
		mergeInterfaceConfigs(&state, compiled, node, logr.Discard())

		assert.ElementsMatch(t, []string{"eth0"}, mapKeys(state.Network.Ethernets))
		assert.ElementsMatch(t, []string{"bond0"}, mapKeys(state.Network.Bonds))
	})

	t.Run("native ethernet of the intent state wins over an InterfaceConfig ethernet", func(t *testing.T) {
		compiled, err := compileInterfaceConfigs([]nc.InterfaceConfig{
			makeInterfaceConfig("ifc", nil, map[string]nc.EthernetConfig{"eth1": {Mtu: ptr(int32(9000))}}, nil),
		})
		require.NoError(t, err)

		state := netplan.NewEmptyState()
		state.Network.Ethernets["eth1"] = netplan.Device{Raw: []byte(`{"addresses":["192.0.2.10/24"]}`)}
		mergeInterfaceConfigs(&state, compiled, node, logr.Discard())

		dev := deviceMap(t, state.Network.Ethernets["eth1"])
		assert.Equal(t, []interface{}{"192.0.2.10/24"}, dev["addresses"])
		assert.NotContains(t, dev, "mtu")
	})

	t.Run("first InterfaceConfig by name wins on the same device", func(t *testing.T) {
		// Input order is reversed on purpose: the result must not depend on it.
		compiled, err := compileInterfaceConfigs([]nc.InterfaceConfig{
			makeInterfaceConfig("b", nil, nil, map[string]nc.BondConfig{"bond0": {Interfaces: []string{"eth2"}}}),
			makeInterfaceConfig("a", nil, nil, map[string]nc.BondConfig{"bond0": {Interfaces: []string{"eth1"}}}),
		})
		require.NoError(t, err)

		state := netplan.NewEmptyState()
		mergeInterfaceConfigs(&state, compiled, node, logr.Discard())

		assert.Equal(t, []interface{}{"eth1"}, deviceMap(t, state.Network.Bonds["bond0"])["interfaces"])
	})

	t.Run("invalid selector is an error", func(t *testing.T) {
		ifc := makeInterfaceConfig("bad", nil, map[string]nc.EthernetConfig{"eth0": {}}, nil)
		ifc.Spec.NodeSelector.MatchExpressions = []metav1.LabelSelectorRequirement{{Key: "role", Operator: "Bogus"}}
		_, err := compileInterfaceConfigs([]nc.InterfaceConfig{ifc})
		require.Error(t, err)
	})
}

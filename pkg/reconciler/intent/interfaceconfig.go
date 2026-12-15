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
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	nc "github.com/telekom/das-schiff-network-operator/api/v1alpha1/network-connector"
	"github.com/telekom/das-schiff-network-operator/pkg/network/netplan"
)

// interfaceConfigDevices holds the netplan devices of one InterfaceConfig
// and the selector for the nodes that receive them.
type interfaceConfigDevices struct {
	name      string
	selector  labels.Selector
	ethernets map[string]netplan.Device
	bonds     map[string]netplan.Device
}

// compileInterfaceConfigs converts the InterfaceConfigs to netplan devices,
// sorted by name. The order decides which InterfaceConfig wins when two
// declare the same device for a node.
func compileInterfaceConfigs(ifconfigs []nc.InterfaceConfig) ([]interfaceConfigDevices, error) {
	result := make([]interfaceConfigDevices, 0, len(ifconfigs))
	for i := range ifconfigs {
		ifc := &ifconfigs[i]
		// An empty selector selects all nodes.
		sel, err := metav1.LabelSelectorAsSelector(&ifc.Spec.NodeSelector)
		if err != nil {
			return nil, fmt.Errorf("InterfaceConfig %s: invalid nodeSelector: %w", ifc.Name, err)
		}
		ethernets, err := buildNetplanEthernets(ifc.Spec.Ethernets)
		if err != nil {
			return nil, fmt.Errorf("InterfaceConfig %s: building netplan ethernets: %w", ifc.Name, err)
		}
		bonds, err := buildNetplanBonds(ifc.Spec.Bonds)
		if err != nil {
			return nil, fmt.Errorf("InterfaceConfig %s: building netplan bonds: %w", ifc.Name, err)
		}
		result = append(result, interfaceConfigDevices{
			name:      ifc.Name,
			selector:  sel,
			ethernets: ethernets,
			bonds:     bonds,
		})
	}
	slices.SortFunc(result, func(a, b interfaceConfigDevices) int { return cmp.Compare(a.name, b.name) })
	return result, nil
}

// mergeInterfaceConfigs adds the ethernets and bonds of the InterfaceConfigs
// that select the node to the state. A device that the state already holds
// keeps its first declaration: the intent state comes first, then the
// InterfaceConfigs in name order.
func mergeInterfaceConfigs(state *netplan.State, ifconfigs []interfaceConfigDevices, node *corev1.Node, logger logr.Logger) {
	nodeLabels := labels.Set(node.Labels)
	for i := range ifconfigs {
		ifc := &ifconfigs[i]
		if !ifc.selector.Matches(nodeLabels) {
			continue
		}
		addNetplanDevices(state.Network.Ethernets, ifc.ethernets, "ethernet", ifc.name, node.Name, logger)
		addNetplanDevices(state.Network.Bonds, ifc.bonds, "bond", ifc.name, node.Name, logger)
	}
}

func addNetplanDevices(dst, src map[string]netplan.Device, kind, source, nodeName string, logger logr.Logger) {
	for name, dev := range src {
		if _, exists := dst[name]; exists {
			// A native ethernet of a Layer2Attachment or an InterfaceConfig
			// earlier in name order already declares the device.
			logger.Info("netplan device already declared, ignoring InterfaceConfig entry",
				"node", nodeName, "interfaceConfig", source, "kind", kind, "device", name)
			continue
		}
		dst[name] = dev
	}
}

// buildNetplanEthernets converts InterfaceConfig ethernets to netplan Device map.
func buildNetplanEthernets(ethernets map[string]nc.EthernetConfig) (map[string]netplan.Device, error) {
	if len(ethernets) == 0 {
		return nil, nil
	}

	result := make(map[string]netplan.Device, len(ethernets))
	for name, cfg := range ethernets {
		dev := make(map[string]interface{})
		if cfg.Mtu != nil {
			dev["mtu"] = *cfg.Mtu
		}
		if cfg.VirtualFunctionCount != nil {
			dev["virtual-function-count"] = *cfg.VirtualFunctionCount
		}

		raw, err := json.Marshal(dev)
		if err != nil {
			return nil, fmt.Errorf("marshaling ethernet %q: %w", name, err)
		}
		result[name] = netplan.Device{Raw: raw}
	}
	return result, nil
}

// buildNetplanBonds converts InterfaceConfig bonds to netplan Device map.
func buildNetplanBonds(bonds map[string]nc.BondConfig) (map[string]netplan.Device, error) {
	if len(bonds) == 0 {
		return nil, nil
	}

	result := make(map[string]netplan.Device, len(bonds))
	for name, cfg := range bonds {
		dev := map[string]interface{}{
			"interfaces": cfg.Interfaces,
		}
		if cfg.Mtu != nil {
			dev["mtu"] = *cfg.Mtu
		}
		if cfg.Parameters != nil {
			params := map[string]interface{}{
				"mode": cfg.Parameters.Mode,
			}
			if cfg.Parameters.MiiMonitorInterval != nil {
				params["mii-monitor-interval"] = *cfg.Parameters.MiiMonitorInterval
			}
			if cfg.Parameters.LacpRate != nil {
				params["lacp-rate"] = *cfg.Parameters.LacpRate
			}
			if cfg.Parameters.UpDelay != nil {
				params["up-delay"] = *cfg.Parameters.UpDelay
			}
			if cfg.Parameters.DownDelay != nil {
				params["down-delay"] = *cfg.Parameters.DownDelay
			}
			if cfg.Parameters.TransmitHashPolicy != nil {
				params["transmit-hash-policy"] = *cfg.Parameters.TransmitHashPolicy
			}
			dev["parameters"] = params
		}

		raw, err := json.Marshal(dev)
		if err != nil {
			return nil, fmt.Errorf("marshaling bond %q: %w", name, err)
		}
		result[name] = netplan.Device{Raw: raw}
	}
	return result, nil
}

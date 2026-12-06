// Copyright 2026 Greenmask Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package composespec builds the compose spec of a live compose project from
// composemodel.IntrospectionResult, complete enough to create it anew. It reads no file.
package composespec

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/rs/zerolog"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

const (
	// pullPolicyMissing keeps a vanished image loud: create must fail rather than
	// quietly build or start something else.
	pullPolicyMissing = "missing"
	// pullPolicyNever guards an upstream no registry holds: a same-named image there is
	// someone else's.
	pullPolicyNever = "never"
)

// The options the daemon writes into a network created without enable_ipv4 or enable_ipv6,
// recording the default it applied; a network that declared the field carries none.
const (
	enableIPv4Option = "com.docker.network.enable_ipv4"
	enableIPv6Option = "com.docker.network.enable_ipv6"
)

var daemonNetworkOptions = []string{enableIPv4Option, enableIPv6Option}

// predefinedNetworks are the daemon's own; a container in one is described by
// network_mode, never by a networks: entry.
var predefinedNetworks = []string{"host", "none", "bridge", "default"}

// Assembler turns an introspection result into a compose project, leaving out what its
// engine stamps by itself.
type Assembler struct {
	engineStamps EngineStamps
}

// NewAssembler builds an Assembler leaving out what stamps names.
func NewAssembler(stamps EngineStamps) *Assembler { return &Assembler{engineStamps: stamps} }

// assembly is what rendering one service reads beyond the service itself.
type assembly struct {
	introspection composemodel.IntrospectionResult
	engineStamps  EngineStamps
	networkKeys   map[string]string
	known         map[string]bool
	// healthchecked are the services whose first replica runs a healthcheck.
	healthchecked map[string]bool
	// serviceByReplica maps a replica's container id to its service: compose writes a service
	// reference as the id of the replica it resolved it to.
	serviceByReplica map[string]string
	// serviceByName maps a replica's container name to its service: a link names its target by name.
	serviceByName map[string]string
	// foreignNames maps a container outside the project, by id and by name, to its name: compose
	// writes a container: namespace as the id it resolved the name to.
	foreignNames map[string]string
}

func newAssembly(introspection composemodel.IntrospectionResult, engineStamps EngineStamps) assembly {
	a := assembly{
		introspection: introspection,
		engineStamps:  engineStamps,
		networkKeys: networkKeys(introspection.Project.Networks, introspection.Project.Services,
			engineStamps.Networking.BridgeNetwork),
		known:            make(map[string]bool, len(introspection.Project.Services)),
		healthchecked:    map[string]bool{},
		serviceByReplica: map[string]string{},
		serviceByName:    map[string]string{},
		foreignNames:     map[string]string{},
	}
	for id, inspect := range introspection.Referenced {
		if name := strings.TrimPrefix(inspect.Name, "/"); name != "" {
			a.foreignNames[id] = name
			a.foreignNames[name] = name
		}
	}
	for _, svc := range introspection.Project.Services {
		a.known[svc.Name] = true
		if len(svc.Containers) > 0 && hasHealthCheck(svc.Containers[0].Inspect.Config) {
			a.healthchecked[svc.Name] = true
		}
		for _, replica := range svc.Containers {
			if replica.ID != "" {
				a.serviceByReplica[replica.ID] = svc.Name
			}
			if replica.Name != "" {
				a.serviceByName[strings.TrimPrefix(replica.Name, "/")] = svc.Name
			}
		}
	}
	return a
}

// Assemble builds the compose spec of the introspected compose project.
func (s *Assembler) Assemble(ctx context.Context, introspection composemodel.IntrospectionResult) (*types.Project, error) {
	if len(introspection.Project.Services) == 0 {
		return nil, fmt.Errorf("compose project %q has no services to act on", introspection.Project.Name)
	}

	a := newAssembly(introspection, s.engineStamps)
	a.warnOnMissingContainers(ctx)
	workingDir, files := projectOrigin(introspection.Project.Services)
	return &types.Project{
		Name:         introspection.Project.Name,
		WorkingDir:   workingDir,
		ComposeFiles: files,
		Services:     a.newServices(ctx),
		Volumes:      newVolumes(introspection.Project.Volumes),
		Networks: newNetworks(introspection.Project.Networks, a.networkKeys,
			staticAddressNetworks(introspection.Project.Services), s.engineStamps.Networking),
	}, nil
}

// newServices renders one ServiceConfig per introspected service.
func (a assembly) newServices(ctx context.Context) types.Services {
	services := make(types.Services, len(a.introspection.Project.Services))
	for _, svc := range a.introspection.Project.Services {
		services[svc.Name] = a.newServiceConfig(svc)
		a.warnOnDivergentReplicas(ctx, svc, services[svc.Name])
	}
	return services
}

// warnOnMissingContainers reports, once each, a container: namespace naming a container the
// daemon no longer has: the spec keeps the id, and a rollback fails to create on it.
func (a assembly) warnOnMissingContainers(ctx context.Context) {
	var warned []string
	for _, svc := range a.introspection.Project.Services {
		for _, replica := range svc.Containers {
			if replica.Inspect.HostConfig == nil {
				continue
			}
			hostConfig := replica.Inspect.HostConfig
			for _, mode := range []string{string(hostConfig.NetworkMode), string(hostConfig.IpcMode), string(hostConfig.PidMode)} {
				ref, ok := strings.CutPrefix(mode, types.ContainerPrefix)
				if !ok || a.serviceByReplica[ref] != "" || a.foreignNames[ref] != "" || slices.Contains(warned, ref) {
					continue
				}
				warned = append(warned, ref)
				zerolog.Ctx(ctx).Warn().Str("service", svc.Name).Str("container", ref).
					Msg("a namespace refers to a container the daemon no longer has; a rollback cannot create the service until it is back")
			}
		}
	}
}

// parseDependsOn parses compose's `service:condition:restart` dependency label. A dependency the
// compose project no longer holds is dropped, so every one kept exists and is required, as compose's default.
func (a assembly) parseDependsOn(label string) types.DependsOnConfig {
	if label == "" {
		return nil
	}
	depends := types.DependsOnConfig{}
	for _, entry := range strings.Split(label, ",") {
		parts := strings.Split(entry, ":")
		if !a.known[parts[0]] {
			continue
		}
		dependency := types.ServiceDependency{Condition: a.defaultCondition(parts[0]), Restart: true, Required: true}
		if len(parts) > 1 {
			dependency.Condition = parts[1]
		}
		if len(parts) > 2 {
			// compose wrote the label; a flag it cannot spell is no reason to fail a rollback.
			if restart, err := strconv.ParseBool(parts[2]); err == nil {
				dependency.Restart = restart
			}
		}
		depends[parts[0]] = dependency
	}
	if len(depends) == 0 {
		return nil
	}
	return depends
}

// defaultCondition is the condition of a dependency whose label names none. compose reads it as
// "healthy if the service has a healthcheck, else running", which no compose file can spell.
func (a assembly) defaultCondition(service string) string {
	if a.healthchecked[service] {
		return types.ServiceConditionHealthy
	}
	return types.ServiceConditionStarted
}

// hasHealthCheck reports a healthcheck the container runs; NONE is compose's disable.
func hasHealthCheck(config *container.Config) bool {
	return config != nil && config.Healthcheck != nil && len(config.Healthcheck.Test) > 0 &&
		config.Healthcheck.Test[0] != "NONE"
}

// newVolumes renders the newVolumes: section. Name is always explicit: it is the docker
// name the capture was taken from, and compose must not prefix it a second time.
func newVolumes(introspected []composemodel.NamedVolume) types.Volumes {
	volumes := make(types.Volumes, len(introspected))
	for _, volume := range introspected {
		if volume.External {
			// compose rejects a declaration of a volume it does not own.
			volumes[volume.Key] = types.VolumeConfig{Name: volume.Name, External: true}
			continue
		}
		volumes[volume.Key] = types.VolumeConfig{
			Name:       volume.Name,
			Driver:     volume.Driver,
			DriverOpts: dropDerivedDriverOpts(volume.DriverOpts),
			Labels:     userLabels(volume.Labels),
		}
	}
	return volumes
}

// newNetworks renders the networks: section, foreign ones keyed by docker name and external.
func newNetworks(
	introspected []composemodel.Network, keys map[string]string, static map[string]bool, networking EngineNetworking,
) types.Networks {
	owned := make(map[string]bool, len(introspected))
	networks := make(types.Networks, len(keys))
	for _, projectNetwork := range introspected {
		owned[projectNetwork.Key] = true
		networks[projectNetwork.Key] = newNetwork(projectNetwork, static[projectNetwork.Name], networking)
	}
	for name, key := range keys {
		if !owned[key] {
			networks[key] = types.NetworkConfig{Name: name, External: true}
		}
	}
	return networks
}

// newNetwork spells a network as its spelling whose config-hash the live network carries; with
// none, it drops the engine's default drivers and declares pools only for a static address.
func newNetwork(projectNetwork composemodel.Network, withPools bool, networking EngineNetworking) types.NetworkConfig {
	inspect := projectNetwork.Inspect
	declared := types.NetworkConfig{
		Name:       projectNetwork.Name,
		Driver:     inspect.Driver,
		DriverOpts: networkOptions(inspect.Options),
		Ipam:       newIPAM(inspect.IPAM, withPools, networking.StampedIPAMOptions),
		Internal:   inspect.Internal,
		Attachable: inspect.Attachable,
		EnableIPv4: declaredIPFamily(inspect.Options, enableIPv4Option, inspect.EnableIPv4),
		EnableIPv6: declaredIPFamily(inspect.Options, enableIPv6Option, inspect.EnableIPv6),
		Labels:     userLabels(inspect.Labels),
	}
	if networking.StampedIPFamilies {
		declared = dropStampedIPFamilies(declared)
	}
	if hash, ok := inspect.Labels[api.ConfigHashLabel]; ok {
		for _, spelling := range newNetworkSpellings(declared, newIPAMPools(inspect.IPAM.Config)) {
			if networkHash(spelling) == hash {
				return spelling
			}
		}
	}
	return dropDefaultDrivers(declared, networking)
}

// newNetworkSpellings are the ways a user may have written network: each driver declared or not,
// its pools left out, declared without the daemon's gateway, or declared whole.
func newNetworkSpellings(network types.NetworkConfig, pools []*types.IPAMPool) []types.NetworkConfig {
	poolSpellings := [][]*types.IPAMPool{nil, withoutGateways(pools), pools}
	spellings := make([]types.NetworkConfig, 0, 4*len(poolSpellings))
	for _, driver := range []string{network.Driver, ""} {
		for _, ipamDriver := range []string{network.Ipam.Driver, ""} {
			for _, declaredPools := range poolSpellings {
				spelling := network
				spelling.Driver = driver
				spelling.Ipam = types.IPAMConfig{
					Driver:  ipamDriver,
					Config:  declaredPools,
					Options: network.Ipam.Options,
				}
				spellings = append(spellings, spelling)
			}
		}
	}
	return spellings
}

// withoutGateways is pools with the gateway left out, as a user declares a subnet whose gateway
// the daemon picks; nil for none.
func withoutGateways(pools []*types.IPAMPool) []*types.IPAMPool {
	if len(pools) == 0 {
		return nil
	}
	spelled := make([]*types.IPAMPool, 0, len(pools))
	for _, pool := range pools {
		spelled = append(spelled, &types.IPAMPool{
			Subnet:             pool.Subnet,
			IPRange:            pool.IPRange,
			AuxiliaryAddresses: pool.AuxiliaryAddresses,
		})
	}
	return spelled
}

// networkHash is compose's config-hash of a network, as its internal confighash.NetworkHash
// computes it: the sha256 of the config's JSON.
func networkHash(network types.NetworkConfig) string {
	raw, err := json.Marshal(&network)
	if err != nil {
		// A NetworkConfig holds strings, bools and maps of strings: it always marshals.
		panic(fmt.Sprintf("marshal a network config: %v", err))
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// dropDefaultDrivers leaves out a driver and an IPAM driver the engine would pick by itself.
func dropDefaultDrivers(network types.NetworkConfig, networking EngineNetworking) types.NetworkConfig {
	if network.Driver == networking.DefaultDriver {
		network.Driver = ""
	}
	if network.Ipam.Driver == networking.DefaultIPAMDriver {
		network.Ipam.Driver = ""
	}
	return network
}

// networkOptions drops the options the daemon writes itself; nil when nothing is left.
func networkOptions(options map[string]string) types.Options {
	kept := types.Options{}
	for key, value := range options {
		if !slices.Contains(daemonNetworkOptions, key) {
			kept[key] = value
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

// dropStampedIPFamilies drops the IP families an engine stamps on a network that declared
// none: IPv4 on, IPv6 off.
func dropStampedIPFamilies(network types.NetworkConfig) types.NetworkConfig {
	if network.EnableIPv4 != nil && *network.EnableIPv4 {
		network.EnableIPv4 = nil
	}
	if network.EnableIPv6 != nil && !*network.EnableIPv6 {
		network.EnableIPv6 = nil
	}
	return network
}

// declaredIPFamily is the declared enable_ipv4 or enable_ipv6, or nil for one the daemon defaulted.
func declaredIPFamily(options map[string]string, defaulted string, enabled bool) *bool {
	if _, ok := options[defaulted]; ok {
		return nil
	}
	return &enabled
}

// newIPAM carries the driver and its options but the ones the engine stamped, and the pools only
// when withPools: a static address needs its pool, while pinning an auto-assigned one risks an
// overlap on create.
func newIPAM(from network.IPAM, withPools bool, stamped map[string]string) types.IPAMConfig {
	var pools []*types.IPAMPool
	if withPools {
		pools = newIPAMPools(from.Config)
	}
	options := newIPAMOptions(from.Options, stamped)
	return types.IPAMConfig{
		Driver:  from.Driver,
		Config:  pools,
		Options: options,
	}
}

// newIPAMOptions is the options an engine did not stamp, nil for none.
func newIPAMOptions(from, stamped map[string]string) types.Options {
	options := maps.Clone(from)
	maps.DeleteFunc(options, func(key, value string) bool {
		stampedValue, ok := stamped[key]
		return ok && stampedValue == value
	})
	if len(options) == 0 {
		return nil
	}
	return types.Options(options)
}

// newIPAMPools spells each pool as compose does, an unset address left out.
func newIPAMPools(from []network.IPAMConfig) []*types.IPAMPool {
	pools := make([]*types.IPAMPool, 0, len(from))
	for _, pool := range from {
		pools = append(pools, &types.IPAMPool{
			Subnet:             toNetString(pool.Subnet),
			Gateway:            toNetString(pool.Gateway),
			IPRange:            toNetString(pool.IPRange),
			AuxiliaryAddresses: toAddrMapping(pool.AuxAddress),
		})
	}
	return pools
}

// staticAddressNetworks are the docker names of the networks in which any replica holds a
// static address.
func staticAddressNetworks(services []composemodel.Service) map[string]bool {
	static := map[string]bool{}
	for _, svc := range services {
		for _, replica := range svc.Containers {
			if replica.Inspect.NetworkSettings == nil {
				continue
			}
			for name, endpoint := range replica.Inspect.NetworkSettings.Networks {
				if hasStaticAddress(endpoint) {
					static[name] = true
				}
			}
		}
	}
	return static
}

// hasStaticAddress reports whether an endpoint was given an address rather than allocated one.
func hasStaticAddress(endpoint *network.EndpointSettings) bool {
	if endpoint == nil || endpoint.IPAMConfig == nil {
		return false
	}
	return endpoint.IPAMConfig.IPv4Address.IsValid() || endpoint.IPAMConfig.IPv6Address.IsValid()
}

// networkKeys maps a network's docker name to its key in the project: a foreign network
// keys under its name, the engine's own bridge network under none.
func networkKeys(introspected []composemodel.Network, services []composemodel.Service, bridgeNetwork string) map[string]string {
	keys := make(map[string]string, len(introspected))
	for _, n := range introspected {
		keys[n.Name] = n.Key
	}
	for _, svc := range services {
		for _, replica := range svc.Containers {
			if replica.Inspect.NetworkSettings == nil {
				continue
			}
			for name := range replica.Inspect.NetworkSettings.Networks {
				if _, ok := keys[name]; !ok && !slices.Contains(predefinedNetworks, name) && name != bridgeNetwork {
					keys[name] = name
				}
			}
		}
	}
	return keys
}

// projectOrigin recovers the directory and files compose stamps on what it
// creates: without them the docker CLI no longer finds the compose project from its path.
func projectOrigin(services []composemodel.Service) (workingDir string, files []string) {
	for _, svc := range services {
		for _, replica := range svc.Containers {
			if dir := replica.Labels[api.WorkingDirLabel]; dir != "" && workingDir == "" {
				workingDir = dir
			}
			if list := replica.Labels[api.ConfigFilesLabel]; list != "" && files == nil {
				files = strings.Split(list, ",")
			}
			if workingDir != "" && files != nil {
				return workingDir, files
			}
		}
	}
	return workingDir, files
}

// userLabels drops what compose, Docker Desktop and arcave stamp themselves, leaving the
// declaration. nil when nothing is left, so an empty map never renders.
func userLabels(labels map[string]string) types.Labels {
	const (
		// composeLabelPrefix marks what compose stamps itself. Compose re-stamps it on
		// create, so the spec must not declare it as the user's own.
		composeLabelPrefix = "com.docker.compose."
		// desktopLabelPrefix marks what Docker Desktop stamps on every container it creates;
		// it is the daemon's, not the user's, and means nothing outside Desktop.
		desktopLabelPrefix = "desktop.docker.io/"
	)

	kept := types.Labels{}
	for key, value := range labels {
		if !strings.HasPrefix(key, composeLabelPrefix) && !strings.HasPrefix(key, desktopLabelPrefix) &&
			// arcave's own labels: a committed layer's statement about its upstream, or a stamp.
			!strings.HasPrefix(key, composemodel.SystemLabelPrefix) {
			kept[key] = value
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

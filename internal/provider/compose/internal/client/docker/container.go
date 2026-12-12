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

package docker

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// shortIDLen is the length of the short container id the daemon reports as a default hostname
// and alias.
const shortIDLen = 12

// RecreateWithImage rebuilds a stopped container from imageRef under the given name and replica
// number, keeping its labels, the image label set to imageRef's id, its host config and endpoints;
// its anonymous volumes are dropped. An image the daemon does not hold is refused before the remove.
func (e *Engine) RecreateWithImage(
	ctx context.Context, containerID string, identity composemodel.ReplicaIdentity, imageRef string,
) (string, error) {
	if identity.Name == "" || identity.Number < 1 {
		return "", fmt.Errorf("container %s: no replica identity to rebuild it as", containerID)
	}
	inspected, err := e.api.ContainerInspect(ctx, containerID, client.ContainerInspectOptions{})
	if err != nil {
		return "", fmt.Errorf("inspect container %s: %w", containerID, err)
	}
	inspect := inspected.Container
	if inspect.Config == nil || inspect.HostConfig == nil {
		return "", fmt.Errorf("container %s reports no configuration to rebuild it from", containerID)
	}
	image, err := e.api.ImageInspect(ctx, imageRef)
	if err != nil {
		return "", fmt.Errorf("inspect image %s: %w", imageRef, err)
	}

	// Config and HostConfig go over whole — environment, labels, healthcheck, mounts,
	// capabilities, resources and the rest are the daemon's own account of a container
	// compose has just created, not a reconstruction of it.
	config := *inspect.Config
	config.Image = imageRef
	config.Hostname = declaredHostname(inspect)
	config.Labels = newReplicaLabels(inspect.Config.Labels, identity.Number, image.ID)
	hostConfig := *inspect.HostConfig
	name := strings.TrimPrefix(inspect.Name, "/")
	networking := newNetworkingConfig(inspect.NetworkSettings, inspect.ID, name, identity.Name)
	platform := imagePlatform(inspect)

	// The empty anonymous volumes compose made for this container go with it; the
	// replacement is handed fresh ones.
	if _, err := e.api.ContainerRemove(ctx, containerID, client.ContainerRemoveOptions{RemoveVolumes: true}); err != nil {
		return "", fmt.Errorf("remove container %s: %w", containerID, err)
	}

	created, err := e.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config:           &config,
		HostConfig:       &hostConfig,
		NetworkingConfig: networking,
		Platform:         platform,
		Name:             identity.Name,
	})
	if err != nil {
		return "", fmt.Errorf("recreate container %s as %s from %s: %w", name, identity.Name, imageRef, err)
	}
	return created.ID, nil
}

// newReplicaLabels is labels, copied, with the container number set to number and the image
// compose names set to imageID, the one the replica now runs on.
func newReplicaLabels(labels map[string]string, number int, imageID string) map[string]string {
	replica := make(map[string]string, len(labels)+2)
	for k, v := range labels {
		replica[k] = v
	}
	replica[composeNumberLabel] = strconv.Itoa(number)
	replica[composeImageLabel] = imageID
	return replica
}

// declaredHostname drops a hostname the daemon derived from the container being
// replaced — it defaults an empty one to the short id — so the replacement is
// given its own rather than inheriting a name for a container that is gone.
func declaredHostname(inspect container.InspectResponse) string {
	if len(inspect.ID) >= shortIDLen && inspect.Config.Hostname == inspect.ID[:shortIDLen] {
		return ""
	}
	return inspect.Config.Hostname
}

// imagePlatform carries the platform of the image the container was created from,
// so an emulated replica rebuilds emulated. Nil when the daemon reports none, which
// is what compose itself passes for a service declaring no platform.
func imagePlatform(inspect container.InspectResponse) *ocispec.Platform {
	if inspect.ImageManifestDescriptor == nil {
		return nil
	}
	return inspect.ImageManifestDescriptor.Platform
}

// newNetworkingConfig keeps what was declared, drops the addresses and ids the daemon
// assigned, and renames the alias compose gave each endpoint from oldName to newName.
func newNetworkingConfig(settings *container.NetworkSettings, oldID, oldName, newName string) *network.NetworkingConfig {
	endpoints := map[string]*network.EndpointSettings{}
	if settings != nil {
		for name, endpoint := range settings.Networks {
			if endpoint == nil {
				continue
			}
			declared := &network.EndpointSettings{
				IPAMConfig: endpoint.IPAMConfig,
				Links:      endpoint.Links,
				Aliases:    renamedAliases(endpoint.Aliases, oldID, oldName, newName),
				MacAddress: endpoint.MacAddress,
				DriverOpts: endpoint.DriverOpts,
				GwPriority: endpoint.GwPriority,
			}
			if endpoint.IPAMConfig != nil {
				declared.IPAMConfig = endpoint.IPAMConfig.Copy()
			}
			endpoints[name] = declared
		}
	}
	return &network.NetworkingConfig{EndpointsConfig: endpoints}
}

// renamedAliases is aliases, copied, with oldName replaced by newName and without the short id
// of oldID, which Podman and Docker API 1.44 report as an alias of the container it names.
func renamedAliases(aliases []string, oldID, oldName, newName string) []string {
	if aliases == nil {
		return nil
	}
	oldShortID := ""
	if len(oldID) >= shortIDLen {
		oldShortID = oldID[:shortIDLen]
	}
	renamed := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		switch alias {
		case oldShortID:
			continue
		case oldName:
			alias = newName
		}
		renamed = append(renamed, alias)
	}
	return renamed
}

// RemoveContainer removes one container, running or not, with its anonymous volumes: what a
// compose project's drop takes of a container compose's own down left.
func (e *Engine) RemoveContainer(ctx context.Context, name string) error {
	if name == "" {
		return fmt.Errorf("cannot remove a container with no name")
	}
	if _, err := e.api.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true}); err != nil {
		return fmt.Errorf("remove container %s: %w", name, err)
	}
	return nil
}

// RemoveNetwork removes one network, never forced: the daemon refuses one a container still uses,
// and that refusal is what says so.
func (e *Engine) RemoveNetwork(ctx context.Context, name string) error {
	if name == "" {
		return fmt.Errorf("cannot remove a network with no name")
	}
	if _, err := e.api.NetworkRemove(ctx, name, client.NetworkRemoveOptions{}); err != nil {
		return fmt.Errorf("remove network %s: %w", name, err)
	}
	return nil
}

// ReadNetworkContainers names, sorted, the containers attached to the network; none for a network
// the daemon does not hold.
func (e *Engine) ReadNetworkContainers(ctx context.Context, name string) ([]string, error) {
	inspected, err := e.api.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
	if cerrdefs.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect network %s: %w", name, err)
	}
	containers := make([]string, 0, len(inspected.Network.Containers))
	for _, endpoint := range inspected.Network.Containers {
		containers = append(containers, endpoint.Name)
	}
	slices.Sort(containers)
	return containers, nil
}

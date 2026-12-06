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

// Package capturepolicy reads a compose project's arcave.* labels and the config's
// defaults into the capture decision for every resource, and spells the decisions back
// out as labels for the spec a savepoint records. Pure computation.
package capturepolicy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog"

	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// serviceLabelKeys are the labels a service may carry; volumeLabelKeys those a named
// volume may.
var (
	serviceLabelKeys = []composemodel.CaptureLabel{
		composemodel.CaptureLabelCapture, composemodel.CaptureLabelVolumeBackend, composemodel.CaptureLabelMountsExclude,
		composemodel.CaptureLabelMountsInclude, composemodel.CaptureLabelMountsFullCopy, composemodel.CaptureLabelMountsCDC,
		composemodel.CaptureLabelWritableLayerCapture, composemodel.CaptureLabelWritableLayerBackend, composemodel.CaptureLabelImageCapture,
		composemodel.CaptureLabelImageRestore, composemodel.CaptureLabelCaptureMode,
		composemodel.CaptureLabelHookPreCapture, composemodel.CaptureLabelHookPreCaptureUser,
		composemodel.CaptureLabelHookPreCaptureTimeout, composemodel.CaptureLabelHookPreCaptureOnError,
		composemodel.CaptureLabelHookPostCapture, composemodel.CaptureLabelHookPostCaptureUser,
		composemodel.CaptureLabelHookPostCaptureTimeout, composemodel.CaptureLabelHookPostCaptureOnError,
	}
	volumeLabelKeys = []composemodel.CaptureLabel{composemodel.CaptureLabelCapture, composemodel.CaptureLabelBackend}
)

// Why a hook's command label cannot be run.
var (
	errUnparsableCommand = errors.New("unparsable command")
	errShellOperator     = errors.New("a shell operator outside quotes")
	errEmptyCommand      = errors.New("want a command")
)

// CaptureDefaults are what the config says of a resource no label names: its backend,
// and whether its kind is captured.
type CaptureDefaults struct {
	VolumeBackend        composeconfig.SnapshotBackendKind
	WritableLayerBackend composeconfig.ImageBackendKind
	// Mode holds a service no arcave.capture.mode label names.
	Mode composeconfig.CaptureMode
	// HookTimeout and HookOnError tune a hook whose labels leave them unset.
	HookTimeout      time.Duration
	HookOnError      composeconfig.HookOnError
	SavepointCapture SavepointCaptureSettings
}

// SavepointCaptureSettings says which kinds of resource a savepoint captures when no
// label says otherwise: the config's capture section, one field per key.
type SavepointCaptureSettings struct {
	WritableLayers   bool
	Images           bool
	NamedVolumes     bool
	BindVolumes      bool
	AnonymousVolumes bool
}

// serviceLabels is one service's arcave.* labels, parsed; a nil field is unset.
type serviceLabels struct {
	name string
	// rawLabels are the service's labels as set, for the sources that name them.
	rawLabels            map[string]string
	capture              *composemodel.CaptureDecision
	volumeBackend        *composeconfig.SnapshotBackendKind
	excludedTargets      []string
	includedTargets      []string
	backendByTarget      map[string]composeconfig.SnapshotBackendKind
	writableLayerCapture *composemodel.CaptureDecision
	writableLayerBackend *composeconfig.ImageBackendKind
	imageCapture         *composemodel.CaptureDecision
	mode                 *composeconfig.CaptureMode
	// preCapture and postCapture are the hooks as the labels set them, their defaults not applied.
	preCapture  *composemodel.Hook
	postCapture *composemodel.Hook
}

// volumeLabels is one named volume's arcave.* labels, parsed; a nil field is unset.
type volumeLabels struct {
	capture *composemodel.CaptureDecision
	backend *composeconfig.SnapshotBackendKind
}

// Resolve decides every resource of the compose project from its labels and defaults, a bind or
// anonymous volume by its service's. Its only failure is a label it cannot act on,
// composemodel.ErrInvalidCapturePolicy: a caller may fall back to ResolveWithoutLabels on any error.
func Resolve(
	ctx context.Context, introspection composemodel.IntrospectionResult, defaults CaptureDefaults,
) (composemodel.CapturePolicy, error) {
	capturePolicy := composemodel.CapturePolicy{
		VolumeBackend:        defaults.VolumeBackend,
		WritableLayerBackend: defaults.WritableLayerBackend,
		Mode:                 defaults.Mode,
		Services:             map[string]composemodel.ServiceDecision{},
		NamedVolumes:         map[string]composemodel.VolumeDecision{},
		Mounts:               map[composemodel.MountRef]composemodel.VolumeDecision{},
	}

	services := map[string]serviceLabels{}
	for _, service := range introspection.Project.Services {
		labels, err := parseServiceLabels(ctx, service, findImageLabels(introspection, service))
		if err != nil {
			return composemodel.CapturePolicy{}, err
		}
		services[service.Name] = labels
		capturePolicy.Services[service.Name] = labels.decideService(defaults)
		for _, mount := range service.Volumes {
			if !isMountOwnedByService(mount) {
				continue
			}
			if err := refuseAnonymousVolumeLabels(mount, service.Name); err != nil {
				return composemodel.CapturePolicy{}, err
			}
			ref := composemodel.MountRef{Service: service.Name, Replica: mount.Replica, Target: mount.Target}
			capturePolicy.Mounts[ref] = labels.decideMount(mount, defaults)
		}
	}

	for _, named := range introspection.Project.Volumes {
		decision, err := decideNamed(ctx, named, services, defaults)
		if err != nil {
			return composemodel.CapturePolicy{}, err
		}
		capturePolicy.NamedVolumes[named.Name] = decision
	}
	return capturePolicy, nil
}

// ResolveWithoutLabels decides every resource by the defaults alone, every label ignored; with no
// label to refuse, it cannot fail.
func ResolveWithoutLabels(introspection composemodel.IntrospectionResult, defaults CaptureDefaults) composemodel.CapturePolicy {
	var (
		services = map[string]composemodel.ServiceDecision{}
		named    = map[string]composemodel.VolumeDecision{}
		mounts   = map[composemodel.MountRef]composemodel.VolumeDecision{}
	)
	for _, service := range introspection.Project.Services {
		unlabelled := serviceLabels{name: service.Name}
		services[service.Name] = unlabelled.decideService(defaults)
		for _, mount := range service.Volumes {
			if !isMountOwnedByService(mount) {
				continue
			}
			ref := composemodel.MountRef{Service: service.Name, Replica: mount.Replica, Target: mount.Target}
			mounts[ref] = unlabelled.decideMount(mount, defaults)
		}
	}
	for _, volume := range introspection.Project.Volumes {
		named[volume.Name] = newDefaultNamedDecision(defaults)
	}
	return composemodel.CapturePolicy{
		VolumeBackend:        defaults.VolumeBackend,
		WritableLayerBackend: defaults.WritableLayerBackend,
		Mode:                 defaults.Mode,
		Services:             services,
		NamedVolumes:         named,
		Mounts:               mounts,
	}
}

// findImageLabels are the labels of the image the service's first replica runs on.
func findImageLabels(introspection composemodel.IntrospectionResult, service composemodel.Service) map[string]string {
	if len(service.Containers) == 0 {
		return nil
	}
	inspect, ok := introspection.Images[service.Containers[0].ImageID()]
	if !ok || inspect.Config == nil {
		return nil
	}
	return inspect.Config.Labels
}

// isMountOwnedByService reports whether a mount is decided per service: a bind or an
// anonymous volume, not inherited through volumes_from. A named volume is decided once
// for every service mounting it.
func isMountOwnedByService(mount composemodel.ServiceVolume) bool {
	isOwnType := mount.Type == composemodel.VolumeTypeBind || mount.Type == composemodel.VolumeTypeAnon
	return isOwnType && mount.InheritedFrom == ""
}

// refuseAnonymousVolumeLabels refuses any arcave.* label on an anonymous volume's mount request.
func refuseAnonymousVolumeLabels(mount composemodel.ServiceVolume, serviceName string) error {
	if mount.Type != composemodel.VolumeTypeAnon || mount.Volume == nil {
		return nil
	}
	labels := mount.Volume.Labels
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		if !strings.HasPrefix(key, composemodel.CaptureLabelPrefix) {
			continue
		}
		return newInvalidLabelError("the anonymous volume at "+mount.Target+" of service "+serviceName,
			composemodel.CaptureLabel(key), labels[key],
			fmt.Sprintf("not a label arcave reads here; name the target in the service's %smounts.* lists",
				composemodel.CaptureLabelPrefix))
	}
	return nil
}

// parseServiceLabels reads and checks a service's labels, its mount targets against
// the mounts it has.
func parseServiceLabels(
	ctx context.Context,
	service composemodel.Service,
	imageLabels map[string]string,
) (serviceLabels, error) {
	where := "service " + service.Name
	raw := service.Labels
	if err := refuseUnknownLabels(ctx, raw, serviceLabelKeys, imageLabels, where); err != nil {
		return serviceLabels{}, err
	}

	labels := serviceLabels{name: service.Name, rawLabels: raw, backendByTarget: map[string]composeconfig.SnapshotBackendKind{}}
	var err error
	if labels.capture, err = parseCaptureLabel(raw, composemodel.CaptureLabelCapture, where); err != nil {
		return serviceLabels{}, err
	}
	if labels.writableLayerCapture, err = parseCaptureLabel(raw, composemodel.CaptureLabelWritableLayerCapture, where); err != nil {
		return serviceLabels{}, err
	}
	if labels.imageCapture, err = parseCaptureLabel(raw, composemodel.CaptureLabelImageCapture, where); err != nil {
		return serviceLabels{}, err
	}
	if labels.volumeBackend, err = parseVolumeBackend(raw, composemodel.CaptureLabelVolumeBackend, where); err != nil {
		return serviceLabels{}, err
	}
	if value, ok := raw[string(composemodel.CaptureLabelWritableLayerBackend)]; ok {
		backend, ok := composeconfig.ParseImageBackend(value)
		if !ok {
			return serviceLabels{}, newInvalidLabelError(
				where, composemodel.CaptureLabelWritableLayerBackend, value, "want dedupcopy or fullcopy")
		}
		labels.writableLayerBackend = &backend
	}
	if value, ok := raw[string(composemodel.CaptureLabelCaptureMode)]; ok {
		mode, ok := composeconfig.ParseCaptureMode(value)
		if !ok {
			return serviceLabels{}, newInvalidLabelError(
				where, composemodel.CaptureLabelCaptureMode, value, "want stop, pause or live")
		}
		labels.mode = &mode
	}
	if value, ok := raw[string(composemodel.CaptureLabelImageRestore)]; ok {
		if _, ok := composemodel.ParseImageRestore(value); !ok {
			return serviceLabels{}, newInvalidLabelError(
				where, composemodel.CaptureLabelImageRestore, value, "want current or savepoint")
		}
	}
	if labels.preCapture, err = parseHookLabels(raw, composemodel.HookPhasePreCapture, where); err != nil {
		return serviceLabels{}, err
	}
	if labels.postCapture, err = parseHookLabels(raw, composemodel.HookPhasePostCapture, where); err != nil {
		return serviceLabels{}, err
	}

	if labels.excludedTargets, err = parseTargets(service, raw, composemodel.CaptureLabelMountsExclude); err != nil {
		return serviceLabels{}, err
	}
	if labels.includedTargets, err = parseTargets(service, raw, composemodel.CaptureLabelMountsInclude); err != nil {
		return serviceLabels{}, err
	}
	for _, target := range labels.includedTargets {
		if slices.Contains(labels.excludedTargets, target) {
			return serviceLabels{}, newInvalidLabelError(where, composemodel.CaptureLabelMountsInclude, raw[string(composemodel.CaptureLabelMountsInclude)],
				fmt.Sprintf("target %s is also in %s", target, composemodel.CaptureLabelMountsExclude))
		}
	}
	for _, targetList := range []struct {
		key     composemodel.CaptureLabel
		backend composeconfig.SnapshotBackendKind
	}{
		{composemodel.CaptureLabelMountsFullCopy, composeconfig.SnapshotBackendFullCopy},
		{composemodel.CaptureLabelMountsCDC, composeconfig.SnapshotBackendCDC},
	} {
		targets, err := parseTargets(service, raw, targetList.key)
		if err != nil {
			return serviceLabels{}, err
		}
		for _, target := range targets {
			if _, taken := labels.backendByTarget[target]; taken {
				return serviceLabels{}, newInvalidLabelError(where, targetList.key, raw[string(targetList.key)],
					fmt.Sprintf("target %s is listed for both %s and %s",
						target, composemodel.CaptureLabelMountsFullCopy, composemodel.CaptureLabelMountsCDC))
			}
			labels.backendByTarget[target] = targetList.backend
		}
	}
	return labels, nil
}

// decideService decides a service's writable layer and image — its own label, else the
// service's arcave.capture, else the config —, its capture mode, its label else the config, and
// its hooks.
func (sl serviceLabels) decideService(defaults CaptureDefaults) composemodel.ServiceDecision {
	writableLayerConfig := newConfigDecision(defaults.SavepointCapture.WritableLayers, "writable_layers")
	writableLayer := composemodel.WritableLayerDecision{
		CaptureDecision: sl.decideWithFallback(sl.writableLayerCapture, writableLayerConfig),
		Backend:         defaults.WritableLayerBackend,
	}
	if sl.writableLayerBackend != nil {
		writableLayer.Backend = *sl.writableLayerBackend
	}
	image := sl.decideWithFallback(sl.imageCapture, newConfigDecision(defaults.SavepointCapture.Images, "images"))
	mode := defaults.Mode
	if sl.mode != nil {
		mode = *sl.mode
	}
	return composemodel.ServiceDecision{
		WritableLayer: writableLayer,
		Image:         image,
		Mode:          mode,
		PreCapture:    withHookDefaults(sl.preCapture, defaults),
		PostCapture:   withHookDefaults(sl.postCapture, defaults),
	}
}

// decideMount decides one bind or anonymous mount of the service, most specific first:
// the target lists, the service's defaults, the config.
func (sl serviceLabels) decideMount(mount composemodel.ServiceVolume, defaults CaptureDefaults) composemodel.VolumeDecision {
	configDecision := newConfigDecision(defaults.SavepointCapture.BindVolumes, "volumes.bind")
	if mount.Type == composemodel.VolumeTypeAnon {
		configDecision = newConfigDecision(defaults.SavepointCapture.AnonymousVolumes, "volumes.anonymous")
	}
	capture, listed := sl.decideByTargetLists(mount.Target)
	if !listed {
		capture = sl.decideByService(configDecision)
	}

	backend, listed := sl.findListedBackend(mount.Target)
	if !listed {
		backend = defaults.VolumeBackend
		if sl.volumeBackend != nil {
			backend = *sl.volumeBackend
		}
	}
	return composemodel.VolumeDecision{CaptureDecision: capture, Backend: backend}
}

// decideByTargetLists is what arcave.mounts.exclude and .include say of a target, if
// either does.
func (sl serviceLabels) decideByTargetLists(target string) (composemodel.CaptureDecision, bool) {
	switch {
	case slices.Contains(sl.excludedTargets, target):
		return newLabelDecision(false, sl.formatListSource(composemodel.CaptureLabelMountsExclude)), true
	case slices.Contains(sl.includedTargets, target):
		return newLabelDecision(true, sl.formatListSource(composemodel.CaptureLabelMountsInclude)), true
	default:
		return composemodel.CaptureDecision{}, false
	}
}

// findListedBackend is the backend the target lists name for a target.
func (sl serviceLabels) findListedBackend(target string) (composeconfig.SnapshotBackendKind, bool) {
	backend, ok := sl.backendByTarget[target]
	return backend, ok
}

// formatListSource names a target list label of the service as a decision's source.
func (sl serviceLabels) formatListSource(key composemodel.CaptureLabel) string {
	return formatLabelSource(key, sl.rawLabels[string(key)], "service "+sl.name)
}

// decideWithFallback is decision when set, else what decideByService says.
func (sl serviceLabels) decideWithFallback(
	decision *composemodel.CaptureDecision, configDecision composemodel.CaptureDecision,
) composemodel.CaptureDecision {
	if decision != nil {
		return *decision
	}
	return sl.decideByService(configDecision)
}

// decideByService is the service's arcave.capture, else configDecision.
func (sl serviceLabels) decideByService(configDecision composemodel.CaptureDecision) composemodel.CaptureDecision {
	if sl.capture != nil {
		return *sl.capture
	}
	return configDecision
}

// decideNamed decides a named volume, most specific first: its own label, what the
// services mounting it say of its target, their arcave.capture, the config.
func decideNamed(
	ctx context.Context, named composemodel.NamedVolume, services map[string]serviceLabels, defaults CaptureDefaults,
) (composemodel.VolumeDecision, error) {
	ownLabels, err := parseVolumeLabels(ctx, named.Labels, "volume "+named.Name)
	if err != nil {
		return composemodel.VolumeDecision{}, err
	}
	listedDecision, listedBackend, err := decideNamedByTargetLists(named, services)
	if err != nil {
		return composemodel.VolumeDecision{}, err
	}

	decision := newDefaultNamedDecision(defaults)
	switch {
	case ownLabels.backend != nil:
		decision.Backend = *ownLabels.backend
	case listedBackend != nil:
		decision.Backend = *listedBackend
	}
	switch {
	case ownLabels.capture != nil:
		decision.CaptureDecision = *ownLabels.capture
	case listedDecision != nil:
		decision.CaptureDecision = *listedDecision
	default:
		if byServices, ok := decideByServicesCapture(named.UsedBy, services); ok {
			decision.CaptureDecision = byServices
		}
	}
	return decision, nil
}

// newDefaultNamedDecision is what the config says of a named volume no label names.
func newDefaultNamedDecision(defaults CaptureDefaults) composemodel.VolumeDecision {
	return composemodel.VolumeDecision{
		CaptureDecision: newConfigDecision(defaults.SavepointCapture.NamedVolumes, "volumes.named"),
		Backend:         defaults.VolumeBackend,
	}
}

// decideNamedByTargetLists is what the services mounting a named volume say of its
// target: left out if any leaves it out, else taken if any takes it, and the backend
// they name, which they must agree on.
func decideNamedByTargetLists(
	named composemodel.NamedVolume, services map[string]serviceLabels,
) (*composemodel.CaptureDecision, *composeconfig.SnapshotBackendKind, error) {
	var (
		capture       *composemodel.CaptureDecision
		agreedBackend *composeconfig.SnapshotBackendKind
		agreedBy      string
	)
	for _, ref := range named.UsedBy {
		labels := services[ref.Service]
		if decision, ok := labels.decideByTargetLists(ref.Target); ok && (capture == nil || capture.Capture) {
			capture = &decision
		}
		backend, ok := labels.findListedBackend(ref.Target)
		if !ok {
			continue
		}
		if agreedBackend != nil && *agreedBackend != backend {
			return nil, nil, fmt.Errorf("%w: services %s and %s name different backends for volume %s",
				composemodel.ErrInvalidCapturePolicy, agreedBy, ref.Service, named.Name)
		}
		agreedBackend, agreedBy = &backend, ref.Service
	}
	return capture, agreedBackend, nil
}

// decideByServicesCapture is what the arcave.capture of the services mounting a volume
// says of it: taken if any takes it, left out if all leave it out.
func decideByServicesCapture(
	refs []composemodel.ServiceReference, services map[string]serviceLabels,
) (composemodel.CaptureDecision, bool) {
	excluded := len(refs) > 0
	for _, ref := range refs {
		capture := services[ref.Service].capture
		if capture != nil && capture.Capture {
			return *capture, true
		}
		if capture == nil {
			excluded = false
		}
	}
	if excluded {
		return newLabelDecision(false, formatLabelSource(composemodel.CaptureLabelCapture, "false", "every service mounting it")), true
	}
	return composemodel.CaptureDecision{}, false
}

// newConfigDecision is the config's decision for a kind: left out when off, naming the
// key that says so.
func newConfigDecision(capture bool, key string) composemodel.CaptureDecision {
	if !capture {
		return composemodel.NewConfigDecision(false, fmt.Sprintf("capture.%s=false in the config", key))
	}
	return composemodel.NewConfigDecision(true, "")
}

// newLabelDecision is a decision a label made.
func newLabelDecision(capture bool, source string) composemodel.CaptureDecision {
	return composemodel.CaptureDecision{Capture: capture, Origin: composemodel.OriginLabel, Source: source}
}

// formatLabelSource is how every decision a label made names it: "<key>=<value> on <where>".
func formatLabelSource(key composemodel.CaptureLabel, value, where string) string {
	return fmt.Sprintf("%s=%s on %s", key, value, where)
}

// parseVolumeLabels reads and checks a named volume's labels.
func parseVolumeLabels(ctx context.Context, labels map[string]string, where string) (volumeLabels, error) {
	if err := refuseUnknownLabels(ctx, labels, volumeLabelKeys, nil, where); err != nil {
		return volumeLabels{}, err
	}
	capture, err := parseCaptureLabel(labels, composemodel.CaptureLabelCapture, where)
	if err != nil {
		return volumeLabels{}, err
	}
	backend, err := parseVolumeBackend(labels, composemodel.CaptureLabelBackend, where)
	if err != nil {
		return volumeLabels{}, err
	}
	return volumeLabels{capture: capture, backend: backend}, nil
}

// refuseUnknownLabels refuses an arcave.* label not among allowed. One the image carries
// with the same value is the image's, not the user's: it is skipped with a warning.
func refuseUnknownLabels(
	ctx context.Context, labels map[string]string, allowed []composemodel.CaptureLabel, imageLabels map[string]string, where string,
) error {
	// Sorted, so of several unknown keys the same one is named every run.
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		if !strings.HasPrefix(key, composemodel.CaptureLabelPrefix) || slices.Contains(allowed, composemodel.CaptureLabel(key)) {
			continue
		}
		if value, ok := imageLabels[key]; ok && value == labels[key] {
			zerolog.Ctx(ctx).Warn().Str("label", key).Str("where", where).
				Msg("the image carries a label arcave does not read; it is ignored")
			continue
		}
		return newInvalidLabelError(where, composemodel.CaptureLabel(key), labels[key],
			fmt.Sprintf("not a label arcave reads here; it reads %s", joinLabels(allowed)))
	}
	return nil
}

// joinLabels lists labels comma-separated, as an error names them.
func joinLabels(labels []composemodel.CaptureLabel) string {
	names := make([]string, 0, len(labels))
	for _, label := range labels {
		names = append(names, label.String())
	}
	return strings.Join(names, ", ")
}

// parseCaptureLabel reads a "true"/"false" label into a decision naming it.
func parseCaptureLabel(labels map[string]string, key composemodel.CaptureLabel, where string) (*composemodel.CaptureDecision, error) {
	value, ok := labels[string(key)]
	if !ok {
		return nil, nil
	}
	var capture bool
	switch value {
	case "true":
		capture = true
	case "false":
	default:
		return nil, newInvalidLabelError(where, key, value, "want true or false")
	}
	decision := newLabelDecision(capture, formatLabelSource(key, value, where))
	return &decision, nil
}

// parseVolumeBackend reads a volume backend token label.
func parseVolumeBackend(labels map[string]string, key composemodel.CaptureLabel, where string) (*composeconfig.SnapshotBackendKind, error) {
	value, ok := labels[string(key)]
	if !ok {
		return nil, nil
	}
	backend, ok := composeconfig.ParseVolumeBackend(value)
	if !ok {
		return nil, newInvalidLabelError(where, key, value, "want fullcopy or cdc")
	}
	return &backend, nil
}

// parseTargets reads a comma-separated target list.
func parseTargets(service composemodel.Service, labels map[string]string, key composemodel.CaptureLabel) ([]string, error) {
	value, ok := labels[string(key)]
	if !ok {
		return nil, nil
	}
	var targets []string
	for _, field := range strings.Split(value, ",") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		target := path.Clean(field)
		if err := requireMountedTarget(service, key, value, target); err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, nil
}

// requireMountedTarget refuses a target that is not one of the service's binds,
// anonymous volumes or named volume mounts.
func requireMountedTarget(service composemodel.Service, key composemodel.CaptureLabel, value, target string) error {
	where := "service " + service.Name
	volumeIdx := slices.IndexFunc(service.Volumes, func(mount composemodel.ServiceVolume) bool {
		return mount.Target == target
	})
	switch {
	case volumeIdx < 0:
		return newInvalidLabelError(where, key, value, "the service mounts nothing at "+target)
	case service.Volumes[volumeIdx].Type != composemodel.VolumeTypeNamed && !isMountOwnedByService(service.Volumes[volumeIdx]):
		return newInvalidLabelError(where, key, value, target+" is not a volume or bind of the service's own")
	}
	return nil
}

// newInvalidLabelError is composemodel.ErrInvalidCapturePolicy naming the label and why.
func newInvalidLabelError(where string, key composemodel.CaptureLabel, value, why string) error {
	return fmt.Errorf("%w: %s=%q on %s: %s", composemodel.ErrInvalidCapturePolicy, key, value, where, why)
}

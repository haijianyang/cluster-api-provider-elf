package v1beta1

import (
	"encoding/json"
	"sort"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	capiv1beta1 "sigs.k8s.io/cluster-api/api/core/v1beta1"
	capiv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	utilconversion "sigs.k8s.io/cluster-api/util/conversion"
	"sigs.k8s.io/controller-runtime/pkg/conversion"

	capev1 "github.com/smartxworks/cluster-api-provider-elf/api/v1beta2"
	capeconditions "github.com/smartxworks/cluster-api-provider-elf/pkg/util/conditions"
)

func convertJSON(src, dst interface{}, drop ...string) error {
	var dstGVK schema.GroupVersionKind
	if dstObject, ok := dst.(runtime.Object); ok {
		dstGVK = dstObject.GetObjectKind().GroupVersionKind()
	}

	b, err := json.Marshal(src)
	if err != nil {
		return err
	}
	if len(drop) > 0 {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(b, &raw); err != nil {
			return err
		}
		for _, key := range drop {
			delete(raw, key)
		}
		b, err = json.Marshal(raw)
		if err != nil {
			return err
		}
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return err
	}
	if dstObject, ok := dst.(runtime.Object); ok && !dstGVK.Empty() {
		dstObject.GetObjectKind().SetGroupVersionKind(dstGVK)
	}
	return nil
}

func (src *ElfCluster) ConvertTo(dstRaw conversion.Hub) error {
	dst := dstRaw.(*capev1.ElfCluster)
	if err := convertJSON(src, dst, "status", "spec"); err != nil {
		return err
	}
	var tower capev1.Tower
	if err := convertJSON(src.Spec.Tower, &tower); err != nil {
		return err
	}
	dst.Spec = capev1.ElfClusterSpec{Cluster: src.Spec.Cluster, StorageCluster: capev1.StorageCluster(src.Spec.StorageCluster), ClusterType: capev1.ElfClusterType(src.Spec.ClusterType), Tower: tower, VMGracefulShutdown: src.Spec.VMGracefulShutdown}
	dst.Spec.ControlPlaneEndpoint = capiv1.APIEndpoint{Host: src.Spec.ControlPlaneEndpoint.Host, Port: src.Spec.ControlPlaneEndpoint.Port}
	dst.Status.Ready = src.Status.Ready
	dst.Status.Deprecated = &capev1.ElfClusterDeprecatedStatus{Conditions: src.Status.Conditions}
	if src.Status.Ready {
		dst.Status.Initialization.Provisioned = boolPtr(true)
	}
	restored := &capev1.ElfCluster{}
	if ok, err := utilconversion.UnmarshalData(src, restored); err != nil {
		return err
	} else if ok {
		dst.Status.Initialization = restored.Status.Initialization
	}
	dst.Status.Conditions = conditionsToV2(src.Status.Conditions, restored)
	for _, name := range sortedFailureDomains(src.Status.FailureDomains) {
		fd := src.Status.FailureDomains[name]
		controlPlane := fd.ControlPlane
		dst.Status.FailureDomains = append(dst.Status.FailureDomains, capiv1.FailureDomain{Name: name, ControlPlane: &controlPlane, Attributes: fd.Attributes})
	}
	return nil
}

func (dst *ElfCluster) ConvertFrom(srcRaw conversion.Hub) error {
	src := srcRaw.(*capev1.ElfCluster)
	if err := convertJSON(src, dst, "status", "spec"); err != nil {
		return err
	}
	var tower Tower
	if err := convertJSON(src.Spec.Tower, &tower); err != nil {
		return err
	}
	dst.Spec = ElfClusterSpec{Cluster: src.Spec.Cluster, StorageCluster: StorageCluster(src.Spec.StorageCluster), ClusterType: ElfClusterType(src.Spec.ClusterType), Tower: tower, VMGracefulShutdown: src.Spec.VMGracefulShutdown, ControlPlaneEndpoint: capiv1beta1.APIEndpoint{Host: src.Spec.ControlPlaneEndpoint.Host, Port: src.Spec.ControlPlaneEndpoint.Port}}
	dst.Status.Ready = src.Status.Ready
	var previous capiv1beta1.Conditions
	if src.Status.Deprecated != nil {
		previous = src.Status.Deprecated.Conditions
	}
	dst.Status.Conditions = conditionsToV1(src.Status.Conditions, previous)
	if src.Status.Initialization.Provisioned != nil {
		dst.Status.Ready = *src.Status.Initialization.Provisioned
	}
	for _, fd := range src.Status.FailureDomains {
		if dst.Status.FailureDomains == nil {
			dst.Status.FailureDomains = make(capiv1beta1.FailureDomains)
		}
		dst.Status.FailureDomains[fd.Name] = capiv1beta1.FailureDomainSpec{ControlPlane: fd.ControlPlane != nil && *fd.ControlPlane, Attributes: fd.Attributes}
	}
	return utilconversion.MarshalData(src, dst)
}

func (src *ElfMachine) ConvertTo(dstRaw conversion.Hub) error {
	dst := dstRaw.(*capev1.ElfMachine)
	if err := convertJSON(src, dst, "status", "spec"); err != nil {
		return err
	}
	dst.Spec = capev1.ElfMachineSpec{ProviderID: valueOrEmpty(src.Spec.ProviderID), FailureDomain: valueOrEmpty(src.Spec.FailureDomain)}
	b, err := json.Marshal(src.Spec)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &dst.Spec); err != nil {
		return err
	}
	dst.Spec.ProviderID, dst.Spec.FailureDomain = valueOrEmpty(src.Spec.ProviderID), valueOrEmpty(src.Spec.FailureDomain)
	b, err = json.Marshal(src.Status)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &dst.Status); err != nil {
		return err
	}
	dst.Status.Ready = src.Status.Ready
	dst.Status.Deprecated = &capev1.ElfMachineDeprecatedStatus{V1Beta1: &capev1.ElfMachineV1Beta1DeprecatedStatus{
		Conditions:     src.Status.Conditions,
		FailureReason:  src.Status.FailureReason,
		FailureMessage: src.Status.FailureMessage,
	}}
	if src.Status.Ready {
		dst.Status.Initialization.Provisioned = boolPtr(true)
	}
	restored := &capev1.ElfMachine{}
	if ok, err := utilconversion.UnmarshalData(src, restored); err != nil {
		return err
	} else if ok {
		dst.Status.Initialization = restored.Status.Initialization
		dst.Status.FailureDomain = restored.Status.FailureDomain
	}
	dst.Status.Conditions = conditionsToV2(src.Status.Conditions, restored)
	return nil
}

func (dst *ElfMachine) ConvertFrom(srcRaw conversion.Hub) error {
	src := srcRaw.(*capev1.ElfMachine)
	if err := convertJSON(src, dst, "status", "spec"); err != nil {
		return err
	}
	b, err := json.Marshal(src.Spec)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &dst.Spec); err != nil {
		return err
	}
	dst.Spec.ProviderID = stringPtr(src.Spec.ProviderID)
	dst.Spec.FailureDomain = stringPtr(src.Spec.FailureDomain)
	b, err = json.Marshal(src.Status)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &dst.Status); err != nil {
		return err
	}
	dst.Status.Ready = src.Status.Ready
	var previous capiv1beta1.Conditions
	if src.Status.Deprecated != nil && src.Status.Deprecated.V1Beta1 != nil {
		previous = src.Status.Deprecated.V1Beta1.Conditions
		dst.Status.FailureReason = src.Status.Deprecated.V1Beta1.FailureReason
		dst.Status.FailureMessage = src.Status.Deprecated.V1Beta1.FailureMessage
	}
	dst.Status.Conditions = conditionsToV1(src.Status.Conditions, previous)
	if src.Status.Initialization.Provisioned != nil {
		dst.Status.Ready = *src.Status.Initialization.Provisioned
	}
	return utilconversion.MarshalData(src, dst)
}

func valueOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
func stringPtr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func sortedFailureDomains(domains capiv1beta1.FailureDomains) []string {
	keys := make([]string, 0, len(domains))
	for key := range domains {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func boolPtr(v bool) *bool { return &v }

func conditionsToV2(src capiv1beta1.Conditions, restored capeconditions.Getter) []metav1.Condition {
	dst := make([]metav1.Condition, 0, len(src))
	for _, c := range src {
		reason := c.Reason
		if reason == "" {
			reason = capeconditions.NoReasonReported
		}
		current := metav1.Condition{
			Type:               string(c.Type),
			Status:             metav1.ConditionStatus(c.Status),
			Reason:             reason,
			Message:            c.Message,
			LastTransitionTime: c.LastTransitionTime,
		}
		// The conversion annotation only describes the generation of an unchanged condition.
		if old := capeconditions.Get(restored, current.Type); old != nil && old.Status == current.Status &&
			old.Reason == current.Reason && old.Message == current.Message && old.LastTransitionTime.Equal(&current.LastTransitionTime) {
			current.ObservedGeneration = old.ObservedGeneration
		}
		dst = append(dst, current)
	}
	return dst
}

func conditionsToV1(src []metav1.Condition, previous capiv1beta1.Conditions) capiv1beta1.Conditions {
	// The controller updates status.conditions. Only severity is specific to v1beta1.
	byType := make(map[capiv1beta1.ConditionType]capiv1beta1.Condition, len(previous))
	for _, c := range previous {
		byType[c.Type] = c
	}
	dst := make(capiv1beta1.Conditions, 0, len(src))
	for _, c := range src {
		legacy := capiv1beta1.Condition{
			Type:               capiv1beta1.ConditionType(c.Type),
			Status:             corev1.ConditionStatus(c.Status),
			Reason:             c.Reason,
			Message:            c.Message,
			LastTransitionTime: c.LastTransitionTime,
		}
		old := byType[legacy.Type]
		if old.Status == legacy.Status && old.Reason == "" && c.Reason == capeconditions.NoReasonReported {
			legacy.Reason = ""
		}
		if old.Status == legacy.Status && old.Reason == legacy.Reason {
			legacy.Severity = old.Severity
		}
		dst = append(dst, legacy)
	}
	return dst
}

func (src *ElfMachineTemplate) ConvertTo(dstRaw conversion.Hub) error {
	return convertJSON(src, dstRaw.(*capev1.ElfMachineTemplate))
}
func (dst *ElfMachineTemplate) ConvertFrom(srcRaw conversion.Hub) error {
	return convertJSON(srcRaw.(*capev1.ElfMachineTemplate), dst)
}
func (src *ElfClusterList) ConvertTo(dstRaw conversion.Hub) error {
	return convertJSON(src, dstRaw.(*capev1.ElfClusterList))
}
func (dst *ElfClusterList) ConvertFrom(srcRaw conversion.Hub) error {
	return convertJSON(srcRaw.(*capev1.ElfClusterList), dst)
}
func (src *ElfMachineList) ConvertTo(dstRaw conversion.Hub) error {
	return convertJSON(src, dstRaw.(*capev1.ElfMachineList))
}
func (dst *ElfMachineList) ConvertFrom(srcRaw conversion.Hub) error {
	return convertJSON(srcRaw.(*capev1.ElfMachineList), dst)
}
func (src *ElfMachineTemplateList) ConvertTo(dstRaw conversion.Hub) error {
	return convertJSON(src, dstRaw.(*capev1.ElfMachineTemplateList))
}
func (dst *ElfMachineTemplateList) ConvertFrom(srcRaw conversion.Hub) error {
	return convertJSON(srcRaw.(*capev1.ElfMachineTemplateList), dst)
}

var _ conversion.Convertible = (*ElfCluster)(nil)
var _ conversion.Convertible = (*ElfMachine)(nil)
var _ conversion.Convertible = (*ElfMachineTemplate)(nil)
var _ = metav1.Condition{}

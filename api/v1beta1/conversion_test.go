package v1beta1

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	capiv1beta1 "sigs.k8s.io/cluster-api/api/core/v1beta1"
	capierrors "sigs.k8s.io/cluster-api/api/deprecated/errors"
	"sigs.k8s.io/controller-runtime/pkg/webhook/conversion"

	capev1 "github.com/smartxworks/cluster-api-provider-elf/api/v1beta2"
	capeconditions "github.com/smartxworks/cluster-api-provider-elf/pkg/util/conditions"
)

func TestMachineConversionPreservesContractFields(t *testing.T) {
	providerID := "elf://machine-1"
	failureReason := capierrors.CreateMachineError
	failureMessage := "Couldn't create machine"
	legacy := &ElfMachine{
		Spec: ElfMachineSpec{ProviderID: &providerID, FailureDomain: strptr("zone-a")},
		Status: ElfMachineStatus{
			Ready:          true,
			Conditions:     capiv1beta1.Conditions{{Type: VMProvisionedCondition, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now()}},
			FailureReason:  &failureReason,
			FailureMessage: &failureMessage,
		},
	}
	modern := &capev1.ElfMachine{}
	if err := legacy.ConvertTo(modern); err != nil {
		t.Fatal(err)
	}
	if modern.Spec.ProviderID != providerID || modern.Spec.FailureDomain != "zone-a" || !modern.Status.Ready || modern.Status.Deprecated == nil || modern.Status.Deprecated.V1Beta1 == nil || len(modern.Status.Deprecated.V1Beta1.Conditions) != 1 {
		t.Fatalf("unexpected converted machine: %#v", modern)
	}
	if modern.Status.Deprecated.V1Beta1.FailureReason == nil || *modern.Status.Deprecated.V1Beta1.FailureReason != failureReason || modern.Status.Deprecated.V1Beta1.FailureMessage == nil || *modern.Status.Deprecated.V1Beta1.FailureMessage != failureMessage {
		t.Fatalf("legacy failure fields were not moved under deprecated.v1beta1: %#v", modern.Status.Deprecated)
	}
	if modern.Status.Initialization.Provisioned == nil || !*modern.Status.Initialization.Provisioned || len(modern.Status.Conditions) != 1 {
		t.Fatalf("v1beta2 initialization and conditions were not projected: %#v", modern.Status)
	}

	roundTrip := &ElfMachine{}
	if err := roundTrip.ConvertFrom(modern); err != nil {
		t.Fatal(err)
	}
	if roundTrip.Spec.ProviderID == nil || *roundTrip.Spec.ProviderID != providerID || roundTrip.Spec.FailureDomain == nil || *roundTrip.Spec.FailureDomain != "zone-a" {
		t.Fatalf("unexpected round trip: %#v", roundTrip)
	}
	if roundTrip.Status.FailureReason == nil || *roundTrip.Status.FailureReason != failureReason || roundTrip.Status.FailureMessage == nil || *roundTrip.Status.FailureMessage != failureMessage {
		t.Fatalf("legacy failure fields were not restored: %#v", roundTrip.Status)
	}
}

func TestClusterConversionMapsFailureDomains(t *testing.T) {
	legacy := &ElfCluster{Status: ElfClusterStatus{FailureDomains: capiv1beta1.FailureDomains{"zone-a": {ControlPlane: true, Attributes: map[string]string{"network": "net-a"}}}}}
	modern := &capev1.ElfCluster{}
	if err := legacy.ConvertTo(modern); err != nil {
		t.Fatal(err)
	}
	if len(modern.Status.FailureDomains) != 1 || modern.Status.FailureDomains[0].Name != "zone-a" || modern.Status.FailureDomains[0].ControlPlane == nil || !*modern.Status.FailureDomains[0].ControlPlane {
		t.Fatalf("unexpected failure domains: %#v", modern.Status.FailureDomains)
	}
	roundTrip := &ElfCluster{}
	if err := roundTrip.ConvertFrom(modern); err != nil {
		t.Fatal(err)
	}
	if len(roundTrip.Status.FailureDomains) != 1 || roundTrip.Status.FailureDomains["zone-a"].Attributes["network"] != "net-a" {
		t.Fatalf("unexpected round trip: %#v", roundTrip.Status.FailureDomains)
	}
}

func TestConversionWebhookUsesDesiredAPIVersion(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := capev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	handler := conversion.NewWebhookHandler(scheme, conversion.NewRegistry())
	tests := []struct {
		name           string
		source         runtime.Object
		desiredVersion string
	}{
		{
			name: "v1beta1 to v1beta2",
			source: &ElfMachine{TypeMeta: metav1.TypeMeta{
				APIVersion: GroupVersion.String(),
				Kind:       "ElfMachine",
			}},
			desiredVersion: capev1.GroupVersion.String(),
		},
		{
			name: "v1beta2 to v1beta1",
			source: &capev1.ElfMachine{TypeMeta: metav1.TypeMeta{
				APIVersion: capev1.GroupVersion.String(),
				Kind:       "ElfMachine",
			}},
			desiredVersion: GroupVersion.String(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rawObject, err := json.Marshal(tt.source)
			if err != nil {
				t.Fatal(err)
			}
			review := apiextensionsv1.ConversionReview{
				APIVersion: apiextensionsv1.SchemeGroupVersion.String(),
				Kind:       "ConversionReview",
				Request: &apiextensionsv1.ConversionRequest{
					UID:               "conversion-test",
					DesiredAPIVersion: tt.desiredVersion,
					Objects:           []runtime.RawExtension{{Raw: rawObject}},
				},
			}
			body, err := json.Marshal(review)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequestWithContext(t.Context(), "POST", "/convert", bytes.NewReader(body))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != 200 {
				t.Fatalf("conversion webhook returned HTTP %d: %s", response.Code, response.Body.String())
			}

			var convertedReview apiextensionsv1.ConversionReview
			if err := json.Unmarshal(response.Body.Bytes(), &convertedReview); err != nil {
				t.Fatal(err)
			}
			if convertedReview.Response == nil {
				t.Fatal("conversion webhook returned no response")
			}
			if convertedReview.Response.Result.Status != metav1.StatusSuccess {
				t.Fatalf("conversion webhook failed: %#v", convertedReview.Response.Result)
			}
			if len(convertedReview.Response.ConvertedObjects) != 1 {
				t.Fatalf("expected one converted object, got %d", len(convertedReview.Response.ConvertedObjects))
			}

			var typeMeta metav1.TypeMeta
			if err := json.Unmarshal(convertedReview.Response.ConvertedObjects[0].Raw, &typeMeta); err != nil {
				t.Fatal(err)
			}
			if typeMeta.APIVersion != tt.desiredVersion {
				t.Fatalf("expected apiVersion %q, got %q", tt.desiredVersion, typeMeta.APIVersion)
			}
			if typeMeta.Kind != "ElfMachine" {
				t.Fatalf("expected kind ElfMachine, got %q", typeMeta.Kind)
			}
		})
	}
}

func strptr(v string) *string { return &v }

func TestClusterConversionUsesCurrentConditions(t *testing.T) {
	legacy := &ElfCluster{}
	legacy.Status.Conditions = capiv1beta1.Conditions{{
		Type: TowerAvailableCondition, Status: corev1.ConditionFalse, Reason: TowerUnreachableReason,
		Severity: capiv1beta1.ConditionSeverityError, LastTransitionTime: metav1.Now(),
	}}
	modern := &capev1.ElfCluster{}
	if err := legacy.ConvertTo(modern); err != nil {
		t.Fatal(err)
	}
	roundTrip := &ElfCluster{}
	if err := roundTrip.ConvertFrom(modern); err != nil {
		t.Fatal(err)
	}
	if got := roundTrip.Status.Conditions[0].Severity; got != capiv1beta1.ConditionSeverityError {
		t.Fatalf("lost severity on unchanged condition: %s", got)
	}

	capeconditions.SetTrue(modern, capev1.TowerAvailableCondition, capev1.TowerAvailableReason)
	if err := roundTrip.ConvertFrom(modern); err != nil {
		t.Fatal(err)
	}
	if got := roundTrip.Status.Conditions[0]; got.Status != corev1.ConditionTrue || got.Reason != "TowerAvailable" || got.Severity != "" {
		t.Fatalf("stale Tower condition: %+v", got)
	}
}

func TestMachineConversionUsesCurrentConditions(t *testing.T) {
	legacy := &ElfMachine{}
	legacy.Status.Conditions = capiv1beta1.Conditions{{
		Type: VMProvisionedCondition, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now(),
	}}
	modern := &capev1.ElfMachine{}
	if err := legacy.ConvertTo(modern); err != nil {
		t.Fatal(err)
	}
	if modern.Status.Conditions[0].Reason == "" {
		t.Error("v1beta2 requires a non-empty reason")
	}
	modern.Generation = 5
	capeconditions.SetFalse(modern, capev1.VMProvisionedCondition, capev1.TaskFailureReason, "task failed")
	roundTrip := &ElfMachine{}
	if err := roundTrip.ConvertFrom(modern); err != nil {
		t.Fatal(err)
	}
	if got := roundTrip.Status.Conditions[0]; got.Status != corev1.ConditionFalse || got.Reason != TaskFailureReason || got.Message != "task failed" {
		t.Fatalf("stale VM condition: %+v", got)
	}
	restored := &capev1.ElfMachine{}
	if err := roundTrip.ConvertTo(restored); err != nil {
		t.Fatal(err)
	}
	if got := restored.Status.Conditions[0].ObservedGeneration; got != modern.Generation {
		t.Fatalf("lost observed generation: %d", got)
	}

	edited := &ElfMachine{}
	if err := edited.ConvertFrom(modern); err != nil {
		t.Fatal(err)
	}
	edited.Status.Conditions[0].Reason = CloningFailedReason
	updated := &capev1.ElfMachine{}
	if err := edited.ConvertTo(updated); err != nil {
		t.Fatal(err)
	}
	if got := updated.Status.Conditions[0]; got.Reason != capev1.CloningFailedReason || got.ObservedGeneration != 0 {
		t.Fatalf("conversion annotation overwrote a v1beta1 update: %+v", got)
	}
}

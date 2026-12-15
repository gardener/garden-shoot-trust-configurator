// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"context"
	"fmt"
	"net/http"

	authenticationv1alpha1 "github.com/gardener/oidc-webhook-authenticator/apis/authentication/v1alpha1"
	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/runtime"
	saauth "k8s.io/apiserver/pkg/authentication/serviceaccount"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/gardener/garden-shoot-trust-configurator/pkg/apis/constants"
)

// Handler is an admission webhook handler that ensures that OpenIDConnect resources managed by the
// Garden Shoot Trust Configurator can only be created, updated or deleted by the configurator itself.
type Handler struct {
	decoder            admission.Decoder
	namespaceName      string
	serviceAccountName string
}

// NewHandler creates a new Handler with the given decoder.
func NewHandler(decoder admission.Decoder, namespace, name string) *Handler {
	return &Handler{
		decoder:            decoder,
		namespaceName:      namespace,
		serviceAccountName: name,
	}
}

// Handle handles admission requests for OpenIDConnect resources. It allows operations on managed resources only to the configurator's service account.
func (h *Handler) Handle(_ context.Context, req admission.Request) admission.Response {
	if saauth.MatchesUsername(h.namespaceName, h.serviceAccountName, req.UserInfo.Username) {
		return admission.Allowed("")
	}

	// If the request is not the trust-configurator service account, check if it involves a managed OpenIDConnect resource.
	managed, err := h.isManagedObject(req)
	if err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	if managed {
		return admission.Denied(fmt.Sprintf("user %q is not allowed to %s managed OpenIDConnect resources", req.UserInfo.Username, req.Operation))
	}

	return admission.Allowed("")
}

func (h *Handler) isManagedObject(req admission.Request) (bool, error) {
	switch req.Operation {
	case admissionv1.Create:
		return h.isManaged(req.Object)
	case admissionv1.Delete:
		return h.isManaged(req.OldObject)
	case admissionv1.Update:
		oldManaged, err := h.isManaged(req.OldObject)
		if err != nil {
			return false, err
		}
		newManaged, err := h.isManaged(req.Object)
		if err != nil {
			return false, err
		}
		return oldManaged || newManaged, nil
	default:
		return false, nil
	}
}

func (h *Handler) isManaged(raw runtime.RawExtension) (bool, error) {
	if len(raw.Raw) == 0 {
		return false, nil
	}

	obj := &authenticationv1alpha1.OpenIDConnect{}
	if err := h.decoder.DecodeRaw(raw, obj); err != nil {
		return false, err
	}

	return obj.Labels[constants.LabelManagedByKey] == constants.LabelManagedByValue, nil
}

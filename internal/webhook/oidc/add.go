// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"github.com/go-logr/logr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/gardener/garden-shoot-trust-configurator/pkg/apis/constants"
)

const (
	// HandlerName is the name of this admission webhook handler.
	HandlerName = "oidc"
	// WebhookPath is the HTTP handler path for this admission webhook handler.
	WebhookPath = "/webhooks/oidc"
)

// AddToManager adds Handler to the given manager.
func AddToManager(mgr manager.Manager, logger logr.Logger) error {
	logger.Info("Adding OIDC webhook handler to manager")

	webhook := &admission.Webhook{
		Handler:      NewHandler(admission.NewDecoder(mgr.GetScheme()), constants.ServiceAccountNamespace, constants.ServiceAccountName),
		RecoverPanic: ptr.To(true),
	}

	mgr.GetWebhookServer().Register(WebhookPath, webhook)
	return nil
}

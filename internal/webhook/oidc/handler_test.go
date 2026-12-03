// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package oidc_test

import (
	"context"
	"net/http"

	"github.com/gardener/gardener/pkg/client/kubernetes"
	authenticationv1alpha1 "github.com/gardener/oidc-webhook-authenticator/apis/authentication/v1alpha1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	admissionv1 "k8s.io/api/admission/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer/json"
	saauth "k8s.io/apiserver/pkg/authentication/serviceaccount"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/gardener/garden-shoot-trust-configurator/internal/webhook/oidc"
	"github.com/gardener/garden-shoot-trust-configurator/pkg/apis/constants"
)

var _ = Describe("#Handler", func() {
	var (
		ctx context.Context

		handler admission.Handler
		request admission.Request
		encoder runtime.Encoder

		responseAllowed admission.Response

		managedOIDC   []byte
		unmanagedOIDC []byte
	)

	BeforeEach(func() {
		ctx = context.Background()

		scheme := runtime.NewScheme()
		Expect(kubernetes.AddGardenSchemeToScheme(scheme)).To(Succeed())
		Expect(authenticationv1.AddToScheme(scheme)).To(Succeed())

		handler = oidc.NewHandler(admission.NewDecoder(scheme), constants.ServiceAccountNamespace, constants.ServiceAccountName)

		encoder = &json.Serializer{}
		request.UserInfo = authenticationv1.UserInfo{
			Username: "system:serviceaccount:garden:some-other-user",
		}
		request.Resource = metav1.GroupVersionResource{
			Resource: "openidconnects",
		}

		var err error
		managedOIDC, err = runtime.Encode(encoder, &authenticationv1alpha1.OpenIDConnect{
			ObjectMeta: metav1.ObjectMeta{
				Name: "example-oidc",
				Labels: map[string]string{
					constants.LabelManagedByKey: constants.LabelManagedByValue,
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())

		unmanagedOIDC, err = runtime.Encode(encoder, &authenticationv1alpha1.OpenIDConnect{
			ObjectMeta: metav1.ObjectMeta{
				Name: "example-oidc",
			},
		})
		Expect(err).NotTo(HaveOccurred())

		responseAllowed = admission.Response{
			AdmissionResponse: admissionv1.AdmissionResponse{
				Allowed: true,
				Result: &metav1.Status{
					Code: int32(http.StatusOK),
				},
			},
		}
	})

	Describe("#Handle", func() {
		Context("requester is the configurator", func() {
			BeforeEach(func() {
				request.UserInfo.Username = saauth.MakeUsername(constants.ServiceAccountNamespace, constants.ServiceAccountName)
			})

			It("should allow CREATE of a managed resource", func() {
				request.Operation = admissionv1.Create
				request.Object.Raw = managedOIDC

				Expect(handler.Handle(ctx, request).Allowed).To(BeTrue())
			})

			It("should allow UPDATE of a managed resource", func() {
				request.Operation = admissionv1.Update
				request.OldObject.Raw = managedOIDC
				request.Object.Raw = managedOIDC

				Expect(handler.Handle(ctx, request).Allowed).To(BeTrue())
			})

			It("should allow DELETE of a managed resource", func() {
				request.Operation = admissionv1.Delete
				request.OldObject.Raw = managedOIDC

				Expect(handler.Handle(ctx, request).Allowed).To(BeTrue())
			})
		})

		Context("requester is not the configurator", func() {
			It("should deny CREATE of a managed resource", func() {
				request.Operation = admissionv1.Create
				request.Object.Raw = managedOIDC

				response := handler.Handle(ctx, request)
				Expect(response.Allowed).To(BeFalse())
				Expect(response.Result.Message).To(ContainSubstring("is not allowed to CREATE managed OpenIDConnect resources"))
			})

			It("should deny UPDATE of a managed resource", func() {
				request.Operation = admissionv1.Update
				request.OldObject.Raw = managedOIDC
				request.Object.Raw = managedOIDC

				response := handler.Handle(ctx, request)
				Expect(response.Allowed).To(BeFalse())
				Expect(response.Result.Message).To(ContainSubstring("is not allowed to UPDATE managed OpenIDConnect resources"))
			})

			It("should deny DELETE of a managed resource", func() {
				request.Operation = admissionv1.Delete
				request.OldObject.Raw = managedOIDC

				response := handler.Handle(ctx, request)
				Expect(response.Allowed).To(BeFalse())
				Expect(response.Result.Message).To(ContainSubstring("is not allowed to DELETE managed OpenIDConnect resources"))
			})

			It("should deny UPDATE that adds the managed-by label to a previously unmanaged resource", func() {
				request.Operation = admissionv1.Update
				request.OldObject.Raw = unmanagedOIDC
				request.Object.Raw = managedOIDC

				response := handler.Handle(ctx, request)
				Expect(response.Allowed).To(BeFalse())
				Expect(response.Result.Message).To(ContainSubstring("is not allowed to UPDATE managed OpenIDConnect resources"))
			})

			It("should deny UPDATE that removes the managed-by label from a managed resource", func() {
				request.Operation = admissionv1.Update
				request.OldObject.Raw = managedOIDC
				request.Object.Raw = unmanagedOIDC

				response := handler.Handle(ctx, request)
				Expect(response.Allowed).To(BeFalse())
				Expect(response.Result.Message).To(ContainSubstring("is not allowed to UPDATE managed OpenIDConnect resources"))
			})

			It("should allow CREATE of an unmanaged resource", func() {
				request.Operation = admissionv1.Create
				request.Object.Raw = unmanagedOIDC

				Expect(handler.Handle(ctx, request)).To(Equal(responseAllowed))
			})

			It("should allow UPDATE of an unmanaged resource", func() {
				request.Operation = admissionv1.Update
				request.OldObject.Raw = unmanagedOIDC
				request.Object.Raw = unmanagedOIDC

				Expect(handler.Handle(ctx, request)).To(Equal(responseAllowed))
			})

			It("should allow DELETE of an unmanaged resource", func() {
				request.Operation = admissionv1.Delete
				request.OldObject.Raw = unmanagedOIDC

				Expect(handler.Handle(ctx, request)).To(Equal(responseAllowed))
			})

			It("should return an error if decoding fails", func() {
				request.Operation = admissionv1.Update
				request.OldObject.Raw = []byte("invalid-json")
				request.Object.Raw = []byte("invalid-json")

				response := handler.Handle(ctx, request)
				Expect(response.Allowed).To(BeFalse())
				Expect(response.Result.Code).To(Equal(int32(http.StatusBadRequest)))
			})
		})
	})
})

// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package reconciler_test

import (
	"context"
	"fmt"
	"time"

	"github.com/gardener/gardener/pkg/api/indexer"
	"github.com/gardener/gardener/pkg/apis/core"
	gardencorev1beta1 "github.com/gardener/gardener/pkg/apis/core/v1beta1"
	v1beta1constants "github.com/gardener/gardener/pkg/apis/core/v1beta1/constants"
	"github.com/gardener/gardener/pkg/client/kubernetes"
	gardenerutils "github.com/gardener/gardener/pkg/utils/gardener"
	authenticationv1alpha1 "github.com/gardener/oidc-webhook-authenticator/apis/authentication/v1alpha1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	logzap "sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	shootcontroller "github.com/gardener/garden-shoot-trust-configurator/internal/reconciler/shoot"
	configv1alpha1 "github.com/gardener/garden-shoot-trust-configurator/pkg/apis/config/v1alpha1"
)

var _ = Describe("#ShootReconciler", func() {
	const (
		shootName        = "my-shoot"
		projectName      = "abc"
		projectNamespace = gardenerutils.ProjectNamespacePrefix + projectName
		finalizer        = "authentication.gardener.cloud/shoot-trust-configurator"
	)

	var (
		ctx context.Context

		reconciler *shootcontroller.Reconciler
		fakeClient client.Client

		project *gardencorev1beta1.Project

		shoot          *gardencorev1beta1.Shoot
		shootUID       = types.UID("39f6d713-99c6-424a-827b-6bc532329b77")
		issuerURL      = fmt.Sprintf("https://discovery.example.com/projects/abc/shoots/%s/issuer", shootUID)
		shootObjectKey client.ObjectKey

		oidc          *authenticationv1alpha1.OpenIDConnect
		oidcObjectKey client.ObjectKey
	)

	BeforeEach(func() {
		ctx = logf.IntoContext(context.Background(), logzap.New(logzap.WriteTo(GinkgoWriter)))

		scheme := runtime.NewScheme()
		Expect(kubernetes.AddGardenSchemeToScheme(scheme)).To(Succeed())
		Expect(authenticationv1alpha1.AddToScheme(scheme)).To(Succeed())

		fakeClient = fake.NewClientBuilder().WithScheme(scheme).WithIndex(&gardencorev1beta1.Project{}, core.ProjectNamespace, indexer.ProjectNamespaceIndexerFunc).Build()
		reconciler = &shootcontroller.Reconciler{
			Client: fakeClient,
			Config: configv1alpha1.ShootControllerConfig{
				SyncPeriod: &metav1.Duration{Duration: time.Hour},
				OIDCConfig: &configv1alpha1.OIDCConfig{
					Audiences:          []string{configv1alpha1.DefaultAudience},
					MaxTokenExpiration: &metav1.Duration{Duration: configv1alpha1.DefaultMaxTokenExpiration},
				},
			},
		}

		project = &gardencorev1beta1.Project{
			Name: projectName,
			Spec: gardencorev1beta1.ProjectSpec{
				Namespace: ptr.To(projectNamespace),
			},
		}

		shoot = &gardencorev1beta1.Shoot{
			Name:      shootName,
			Namespace: projectNamespace,
			UID:       shootUID,
			Annotations: map[string]string{
				"authentication.gardener.cloud/issuer":  "managed",
				"authentication.gardener.cloud/trusted": "true",
			},
			Finalizers: []string{finalizer},
			Status: gardencorev1beta1.ShootStatus{
				AdvertisedAddresses: []gardencorev1beta1.ShootAdvertisedAddress{
					{
						Name: v1beta1constants.AdvertisedAddressServiceAccountIssuer,
						URL:  issuerURL,
					},
				},
			},
		}
		shootObjectKey = client.ObjectKey{Namespace: projectNamespace, Name: shootName}

		oidc = &authenticationv1alpha1.OpenIDConnect{
			Name: shootcontroller.GetOIDCResourceName(shoot),
		}
		oidcObjectKey = client.ObjectKey{Name: oidc.Name}
	})

	Describe("#Reconcile", func() {
		It("should create OIDC resource", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).ToNot(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{RequeueAfter: time.Hour}))

			Expect(fakeClient.Get(ctx, oidcObjectKey, oidc)).To(Succeed())
			Expect(oidc).To(Equal(
				&authenticationv1alpha1.OpenIDConnect{
					Name: oidc.Name,
					Labels: map[string]string{
						"app.kubernetes.io/managed-by": "garden-shoot-trust-configurator",
					},
					ResourceVersion: "1",
					Spec: authenticationv1alpha1.OIDCAuthenticationSpec{
						IssuerURL:                 issuerURL,
						Audiences:                 []string{"garden"},
						UsernameClaim:             ptr.To("sub"),
						UsernamePrefix:            ptr.To(fmt.Sprintf("ns:%s:shoot:%s:%s:", shoot.Namespace, shoot.Name, string(shoot.UID))),
						GroupsClaim:               ptr.To("groups"),
						GroupsPrefix:              ptr.To(fmt.Sprintf("ns:%s:shoot:%s:%s:", shoot.Namespace, shoot.Name, string(shoot.UID))),
						MaxTokenExpirationSeconds: ptr.To(int64(7200)),
					},
				},
			))
		})

		It("should create OIDC resource when shoot annotation is set to 'True'", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Annotations["authentication.gardener.cloud/trusted"] = "True"
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).ToNot(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{RequeueAfter: time.Hour}))

			Expect(fakeClient.Get(ctx, oidcObjectKey, oidc)).To(Succeed())
			Expect(oidc).To(Equal(
				&authenticationv1alpha1.OpenIDConnect{
					Name: oidc.Name,
					Labels: map[string]string{
						"app.kubernetes.io/managed-by": "garden-shoot-trust-configurator",
					},
					ResourceVersion: "1",
					Spec: authenticationv1alpha1.OIDCAuthenticationSpec{
						IssuerURL:                 issuerURL,
						Audiences:                 []string{"garden"},
						UsernameClaim:             ptr.To("sub"),
						UsernamePrefix:            ptr.To(fmt.Sprintf("ns:%s:shoot:%s:%s:", shoot.Namespace, shoot.Name, string(shoot.UID))),
						GroupsClaim:               ptr.To("groups"),
						GroupsPrefix:              ptr.To(fmt.Sprintf("ns:%s:shoot:%s:%s:", shoot.Namespace, shoot.Name, string(shoot.UID))),
						MaxTokenExpirationSeconds: ptr.To(int64(7200)),
					},
				},
			))
		})

		It("should add trust-configurator shoot finalizer if missing", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Finalizers = nil
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).ToNot(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{RequeueAfter: time.Hour}))

			var updatedShoot gardencorev1beta1.Shoot
			Expect(fakeClient.Get(ctx, shootObjectKey, &updatedShoot)).To(Succeed())
			Expect(updatedShoot.Finalizers).To(ContainElement(finalizer))
		})

		It("should delete OIDC resource because shoot has no managed issuer annotation", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Annotations = map[string]string{}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())
			// Create OIDC resource that should be deleted
			Expect(fakeClient.Create(ctx, oidc)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).ToNot(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should delete OIDC resource because shoot is not trusted", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Annotations = map[string]string{
				"authentication.gardener.cloud/issuer":  "managed",
				"authentication.gardener.cloud/trusted": "false",
			}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())
			// Create OIDC resource that should be deleted
			Expect(fakeClient.Create(ctx, oidc)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).ToNot(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should do nothing when shoot is not trusted and OIDC resource does not exist", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Annotations = map[string]string{
				"authentication.gardener.cloud/issuer":  "managed",
				"authentication.gardener.cloud/trusted": "false",
			}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).ToNot(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should delete OIDC resource because shoot is being deleted", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			// Adding a finalizer to simulate that the shoot is being deleted and not yet fully deleted to trigger the shoot.DeletionTimestamp check
			// Even if the trust-configurator finalizer is missing, we want to ensure that the OIDC resource is deleted
			shoot.Finalizers = []string{"some/finalizer"}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())
			// Create OIDC resource that should be deleted
			Expect(fakeClient.Create(ctx, oidc)).To(Succeed())

			Expect(fakeClient.Delete(ctx, shoot)).To(Succeed())
			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).ToNot(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
			Expect(fakeClient.Get(ctx, shootObjectKey, shoot)).To(Succeed())
		})

		It("should delete OIDC resource because shoot annotation is invalid", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Annotations = map[string]string{
				"authentication.gardener.cloud/issuer":  "managed",
				"authentication.gardener.cloud/trusted": "foo",
			}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())
			// Create OIDC resource that should be deleted
			Expect(fakeClient.Create(ctx, oidc)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).ToNot(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should result in error because shoot status.advertisedAddresses is empty", func() {
			shoot.Status.AdvertisedAddresses = nil
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).To(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should result in error because shoot status.advertisedAddresses has no service account issuer", func() {
			shoot.Status.AdvertisedAddresses = []gardencorev1beta1.ShootAdvertisedAddress{
				{
					Name: "foo",
					URL:  "https://foo",
				},
			}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).To(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should result in error when no project exists for the shoot namespace", func() {
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to get project for namespace"))
			Expect(res).To(Equal(ctrl.Result{}))

			oidcList := &authenticationv1alpha1.OpenIDConnectList{}
			Expect(fakeClient.List(ctx, oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should result in error when the advertised issuer URL is bound to a different project", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Status.AdvertisedAddresses = []gardencorev1beta1.ShootAdvertisedAddress{
				{
					Name: v1beta1constants.AdvertisedAddressServiceAccountIssuer,
					URL:  "https://discovery.example.com/projects/other-project/shoots/xyz/issuer",
				},
			}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not bound to shoot"))
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should result in error when the advertised issuer URL is bound to a different shoot's UID", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Status.AdvertisedAddresses = []gardencorev1beta1.ShootAdvertisedAddress{
				{
					Name: v1beta1constants.AdvertisedAddressServiceAccountIssuer,
					URL:  "https://discovery.example.com/projects/abc/shoots/xyz/issuer",
				},
			}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not bound to shoot"))
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should result in error when the advertised issuer URL does not have the expected managed issuer path", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Status.AdvertisedAddresses = []gardencorev1beta1.ShootAdvertisedAddress{
				{
					Name: v1beta1constants.AdvertisedAddressServiceAccountIssuer,
					URL:  "https://discovery.example.com/some/other/path",
				},
			}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not bound to shoot"))
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should result in error when the advertised issuer URL is not valid", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			shoot.Status.AdvertisedAddresses = []gardencorev1beta1.ShootAdvertisedAddress{
				{
					Name: v1beta1constants.AdvertisedAddressServiceAccountIssuer,
					URL:  "https:/discovery.example.com/some/other/path",
				},
			}
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not bound to shoot"))
			Expect(res).To(Equal(ctrl.Result{}))

			var oidcList authenticationv1alpha1.OpenIDConnectList
			Expect(fakeClient.List(ctx, &oidcList)).To(Succeed())
			Expect(oidcList.Items).To(BeEmpty())
		})

		It("should result in error when another managed OIDC resource already uses the same issuer", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			conflictingOIDC := &authenticationv1alpha1.OpenIDConnect{
				Name: "other-ns--other-shoot--other-uid",
				Labels: map[string]string{
					"app.kubernetes.io/managed-by": "garden-shoot-trust-configurator",
				},
				Spec: authenticationv1alpha1.OIDCAuthenticationSpec{
					IssuerURL: issuerURL,
				},
			}
			Expect(fakeClient.Create(ctx, conflictingOIDC)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("already registered"))
			Expect(res).To(Equal(ctrl.Result{}))
		})

		It("should result in error when an unmanaged OIDC resource already uses the same issuer", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			conflictingOIDC := &authenticationv1alpha1.OpenIDConnect{
				Name: "manually-created-oidc",
				Spec: authenticationv1alpha1.OIDCAuthenticationSpec{
					IssuerURL: issuerURL,
				},
			}
			Expect(fakeClient.Create(ctx, conflictingOIDC)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("already registered"))
			Expect(res).To(Equal(ctrl.Result{}))
		})

		It("should not consider the shoot's own OIDC resource as a duplicate", func() {
			Expect(fakeClient.Create(ctx, project)).To(Succeed())
			Expect(fakeClient.Create(ctx, shoot)).To(Succeed())

			existingOIDC := &authenticationv1alpha1.OpenIDConnect{
				Name: shootcontroller.GetOIDCResourceName(shoot),
				Labels: map[string]string{
					"app.kubernetes.io/managed-by": "garden-shoot-trust-configurator",
				},
				Spec: authenticationv1alpha1.OIDCAuthenticationSpec{
					IssuerURL: issuerURL,
				},
			}
			Expect(fakeClient.Create(ctx, existingOIDC)).To(Succeed())

			res, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: shootObjectKey})
			Expect(err).ToNot(HaveOccurred())
			Expect(res).To(Equal(ctrl.Result{RequeueAfter: time.Hour}))
		})
	})
})

// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/gardener/gardener/pkg/api/indexer"
	"github.com/gardener/gardener/pkg/client/kubernetes"
	gardenerhealthz "github.com/gardener/gardener/pkg/healthz"
	"github.com/gardener/gardener/pkg/logger"
	authenticationv1alpha1 "github.com/gardener/oidc-webhook-authenticator/apis/authentication/v1alpha1"
	"github.com/go-logr/logr"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/component-base/version"
	"k8s.io/component-base/version/verflag"
	"k8s.io/klog/v2"
	"k8s.io/utils/clock"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	controllerconfig "sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	"github.com/gardener/garden-shoot-trust-configurator/internal/reconciler/garbagecollector"
	shootcontroller "github.com/gardener/garden-shoot-trust-configurator/internal/reconciler/shoot"
	oidcwebhook "github.com/gardener/garden-shoot-trust-configurator/internal/webhook/oidc"
	configv1alpha1 "github.com/gardener/garden-shoot-trust-configurator/pkg/apis/config/v1alpha1"
)

// AppName is the name of the application.
const AppName = "garden-shoot-trust-configurator"

// NewCommand is the root command for Garden shoot trust configurator server.
func NewCommand() *cobra.Command {
	opt := newOptions()

	cmd := &cobra.Command{
		Use:   AppName,
		Short: "Launch the " + AppName,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := opt.Complete(); err != nil {
				return err
			}
			if err := opt.Validate(); err != nil {
				return fmt.Errorf("cannot validate options: %w", err)
			}

			logLevel, logFormat := opt.LogConfig()
			log, err := logger.NewZapLogger(logLevel, logFormat)
			if err != nil {
				return fmt.Errorf("error instantiating zap logger: %w", err)
			}

			logf.SetLogger(log)
			klog.SetLogger(log)

			log.Info("Starting application", "app", AppName, "version", version.Get())
			cmd.Flags().VisitAll(func(flag *pflag.Flag) {
				log.Info("Flag", "name", flag.Name, "value", flag.Value, "default", flag.DefValue)
			})

			return run(cmd.Context(), log, opt.config, opt.kubeconfig)
		},
		PreRunE: func(_ *cobra.Command, _ []string) error {
			verflag.PrintAndExitIfRequested()
			return nil
		},
	}

	flags := cmd.Flags()
	opt.addFlags(flags)

	return cmd
}

func run(ctx context.Context, log logr.Logger, cfg *configv1alpha1.GardenShootTrustConfiguratorConfiguration, kubeconfigPath string) error {
	targetClusterConfig, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath)
	if err != nil {
		return fmt.Errorf("failed to load target cluster config: %w", err)
	}

	scheme := runtime.NewScheme()
	utilruntime.Must(kubernetes.AddGardenSchemeToScheme(scheme))
	utilruntime.Must(authenticationv1alpha1.AddToScheme(scheme))

	log.Info("Setting up manager")
	mgr, err := ctrl.NewManager(targetClusterConfig, ctrl.Options{
		Logger: log.WithName("manager"),
		Scheme: scheme,
		Metrics: metricsserver.Options{
			BindAddress: net.JoinHostPort(cfg.Server.Metrics.BindAddress, strconv.Itoa(cfg.Server.Metrics.Port)),
		},
		GracefulShutdownTimeout: ptr.To(5 * time.Second),

		LeaderElection:                *cfg.LeaderElection.LeaderElect,
		LeaderElectionResourceLock:    cfg.LeaderElection.ResourceLock,
		LeaderElectionID:              cfg.LeaderElection.ResourceName,
		LeaderElectionNamespace:       cfg.LeaderElection.ResourceNamespace,
		LeaderElectionReleaseOnCancel: true,
		LeaseDuration:                 &cfg.LeaderElection.LeaseDuration.Duration,
		RenewDeadline:                 &cfg.LeaderElection.RenewDeadline.Duration,
		RetryPeriod:                   &cfg.LeaderElection.RetryPeriod.Duration,

		PprofBindAddress: "",
		HealthProbeBindAddress: net.JoinHostPort(
			cfg.Server.HealthProbes.BindAddress,
			strconv.Itoa(cfg.Server.HealthProbes.Port)),

		Controller: controllerconfig.Controller{
			RecoverPanic: ptr.To(true),
		},

		WebhookServer: webhook.NewServer(webhook.Options{
			Host:    cfg.Server.Webhooks.BindAddress,
			Port:    cfg.Server.Webhooks.Port,
			CertDir: cfg.Server.Webhooks.TLS.ServerCertDir,
		}),
	})
	if err != nil {
		return fmt.Errorf("unable to create manager: %w", err)
	}

	log.Info("Adding field indexes to informers")
	if err := indexer.AddProjectNamespace(ctx, mgr.GetFieldIndexer()); err != nil {
		return fmt.Errorf("failed adding indexes: %w", err)
	}

	log.Info("Setting up health check endpoints")
	if err := mgr.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return err
	}
	if err := mgr.AddHealthzCheck("informer-sync", gardenerhealthz.NewCacheSyncHealthzWithDeadline(mgr.GetLogger(), clock.RealClock{}, mgr.GetCache(), gardenerhealthz.DefaultCacheSyncDeadline)); err != nil {
		return err
	}
	if err := mgr.AddReadyzCheck("informer-sync", gardenerhealthz.NewCacheSyncHealthz(mgr.GetCache())); err != nil {
		return err
	}
	if err := mgr.AddReadyzCheck("webhook-server", mgr.GetWebhookServer().StartedChecker()); err != nil {
		return err
	}

	// Setup all Controllers
	if err := (&shootcontroller.Reconciler{
		Config: cfg.Controllers.Shoot,
	}).SetupWithManager(mgr); err != nil {
		return fmt.Errorf("unable to create shoot reconcile controller: %w", err)
	}

	if err := (&garbagecollector.Reconciler{
		Config: cfg.Controllers.GarbageCollector,
		Clock:  clock.RealClock{},
	}).SetupWithManager(mgr); err != nil {
		return fmt.Errorf("unable to create garbage collector controller: %w", err)
	}

	log.Info("Adding webhook handler to manager")
	if err := oidcwebhook.AddToManager(mgr, log); err != nil {
		return fmt.Errorf("failed adding webhook handler to manager: %w", err)
	}

	log.Info("Starting manager")
	return mgr.Start(ctx)
}

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/netmon/pkg/collector"
	"github.com/netmon/pkg/config"
	"github.com/netmon/pkg/exporter"
	"github.com/netmon/pkg/k8s"
)

var (
	version   = "dev"
	buildDate = "unknown"
	gitCommit = "unknown"
)

var rootCmd = &cobra.Command{
	Use:   "netmon",
	Short: "eBPF-based network monitoring for Kubernetes",
	Long: `netmon is a high-performance network monitoring solution for Kubernetes
that uses eBPF to track network connections with minimal overhead.`,
	Run: run,
}

func init() {
	rootCmd.PersistentFlags().String("config", "/etc/netmon/config.yaml", "Path to configuration file")
	rootCmd.PersistentFlags().String("log-level", "info", "Log level (debug, info, warn, error)")
	rootCmd.PersistentFlags().Int("metrics-port", 9090, "Port for Prometheus metrics")
	rootCmd.PersistentFlags().Bool("enable-pprof", false, "Enable pprof debug endpoints")

	viper.BindPFlags(rootCmd.PersistentFlags())
	viper.SetEnvPrefix("NETMON")
	viper.AutomaticEnv()
}

func run(cmd *cobra.Command, args []string) {
	// Setup signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	// Load configuration
	cfg, err := config.LoadConfig(viper.GetString("config"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	// Initialize Kubernetes client
	k8sClient, err := k8s.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize Kubernetes client: %v\n", err)
		os.Exit(1)
	}

	// Initialize metrics exporter
	metricsExporter := exporter.NewPrometheusExporter(viper.GetInt("metrics-port"))
	if err := metricsExporter.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start metrics exporter: %v\n", err)
		os.Exit(1)
	}

	// Initialize eBPF collector
	ebpfCollector, err := collector.NewCollector(cfg, k8sClient, metricsExporter)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize eBPF collector: %v\n", err)
		os.Exit(1)
	}

	// Start the collector
	if err := ebpfCollector.Start(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start collector: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("netmon %s (commit: %s, built: %s) started\n", version, gitCommit, buildDate)
	fmt.Printf("Listening for metrics on :%d\n", viper.GetInt("metrics-port"))

	// Wait for signal
	<-sigCh
	fmt.Println("\nShutting down...")

	// Cleanup
	cancel()
	ebpfCollector.Stop()
	metricsExporter.Stop()
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
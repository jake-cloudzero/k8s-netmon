package collector

import (
	"fmt"
	"os"
	
	"github.com/netmon/pkg/config"
)

// CompileTestConfig compiles a config for testing by using reflection to call the private compile method
func CompileTestConfig(cfg *config.Config) error {
	// The compile() method is private, so we need to trigger it by actually loading the config
	// We'll create a temporary file and reload it
	data := []byte(`
apiVersion: netmon.io/v1
kind: NetworkClassification
metadata:
  name: test
spec:
  internalNetworks:
`)
	
	for _, network := range cfg.Spec.InternalNetworks {
		data = append(data, []byte(fmt.Sprintf("    - name: %s\n      cidrs:\n", network.Name))...)
		for _, cidr := range network.CIDRs {
			data = append(data, []byte(fmt.Sprintf("        - %s\n", cidr))...)
		}
	}
	
	tmpfile, err := os.CreateTemp("", "test-config-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(tmpfile.Name())
	
	if _, err := tmpfile.Write(data); err != nil {
		return err
	}
	if err := tmpfile.Close(); err != nil {
		return err
	}
	
	// Reload the config which will trigger compilation
	newCfg, err := config.LoadConfig(tmpfile.Name())
	if err != nil {
		return err
	}
	
	// Copy the compiled internal networks back
	cfg.Spec.InternalNetworks = newCfg.Spec.InternalNetworks
	cfg.Spec.ExternalServices = newCfg.Spec.ExternalServices
	
	return nil
}
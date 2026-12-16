package main

import (
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"os"
)

// Generate the module inventory from each actual executable, without running it.
func moduleInventory(binary, version, path string) error {
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		return err
	}
	type component struct {
		Type    string `json:"type"`
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	deps := []component{{"library", "stdlib", info.GoVersion}}
	for _, m := range info.Deps {
		if m.Replace != nil {
			m = m.Replace
		}
		if m.Version == "" {
			return fmt.Errorf("release cannot contain unversioned replacements")
		}
		deps = append(deps, component{"library", m.Path, m.Version})
	}
	data, err := json.MarshalIndent(map[string]any{
		"bomFormat": "CycloneDX", "specVersion": "1.5", "version": 1,
		"metadata":   map[string]any{"component": component{"application", "opcode", version}},
		"components": deps}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}

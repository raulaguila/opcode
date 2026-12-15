package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/stretchr/testify/require"
)

func TestConfigurationSchema(t *testing.T) {
	schema := generateSchema()
	// Runtime rejects unknown keys, so an omitted field makes valid user
	// configuration fail validation in editors.
	properties := schema["properties"].(map[string]any)
	runtime := properties["runtime"].(map[string]any)["properties"].(map[string]any)
	for _, field := range reflect.VisibleFields(reflect.TypeFor[config.RuntimeConfig]()) {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		require.Contains(t, runtime, name, "document runtime.%s in the generator", name)
	}

	committed, err := os.ReadFile("../../opcode-schema.json")
	require.NoError(t, err)
	generated, err := json.Marshal(schema)
	require.NoError(t, err)
	require.JSONEq(t, string(generated), string(committed), "regenerate with go run ./cmd/schema > opcode-schema.json")
}

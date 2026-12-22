// Copyright Amazon.com Inc. or its affiliates. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License"). You may
// not use this file except in compliance with the License. A copy of the
// License is located at
//
//     http://aws.amazon.com/apache2.0/
//
// or in the "license" file accompanying this file. This file is distributed
// on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either
// express or implied. See the License for the specific language governing
// permissions and limitations under the License.

package ack_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ghodss/yaml"
	"github.com/stretchr/testify/require"

	"github.com/aws-controllers-k8s/code-generator/pkg/generate/ack"
	"github.com/aws-controllers-k8s/code-generator/pkg/metadata"
	"github.com/aws-controllers-k8s/code-generator/pkg/testutil"
)

func TestHelmDeploymentStrategy(t *testing.T) {
	helm, err := exec.LookPath("helm")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("helm is required in CI: %v", err)
		}
		t.Skip("helm is required to render the generated chart")
	}

	model := testutil.NewModelForService(t, "mq")
	release, err := ack.Release(model, &metadata.ServiceMetadata{}, []string{"../../../templates"}, "1.0.0", "example/mq", "ack-mq-controller")
	require.NoError(t, err)
	require.NoError(t, release.Execute())

	chart := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(chart, "templates"), 0755))
	for _, path := range []string{"Chart.yaml", "values.yaml", "values.schema.json", "templates/_helpers.tpl", "templates/deployment.yaml"} {
		file := release.Executed()["helm/"+path]
		require.NotNil(t, file, path)
		require.NoError(t, os.WriteFile(filepath.Join(chart, path), file.Bytes(), 0644))
	}

	recreate := map[string]any{"type": "Recreate"}
	defaultRolling := map[string]any{
		"type":          "RollingUpdate",
		"rollingUpdate": map[string]any{"maxSurge": "25%", "maxUnavailable": "25%"},
	}
	customRolling := map[string]any{
		"type":          "RollingUpdate",
		"rollingUpdate": map[string]any{"maxSurge": "40%"},
	}
	for _, tc := range []struct {
		name     string
		override string
		want     map[string]any
	}{
		{"defaults", "", recreate},
		{"zero replicas", "deployment.replicas=0", recreate},
		{"API-defaulted replicas", "deployment.replicas=null", recreate},
		{"single elected replica", "leaderElection.enabled=true", defaultRolling},
		{"multiple replicas", "deployment.replicas=2", defaultRolling},
		{"elected replicas", "deployment.replicas=2,leaderElection.enabled=true", defaultRolling},
		{"explicit rolling strategy", "deployment.strategy.type=RollingUpdate,deployment.strategy.rollingUpdate.maxSurge=40%", customRolling},
		{"explicit recreate with election", "leaderElection.enabled=true,deployment.strategy.type=Recreate", recreate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"template", "test", chart, "--show-only", "templates/deployment.yaml", "--set", "aws.region=us-west-2"}
			if tc.override != "" {
				args = append(args, "--set", tc.override)
			}
			cmd := exec.Command(helm, args...)
			cmd.Stderr = os.Stderr
			out, err := cmd.Output()
			require.NoError(t, err)
			var deployment struct {
				Spec struct{ Strategy map[string]any }
			}
			require.NoError(t, yaml.Unmarshal(out, &deployment))
			require.Equal(t, tc.want, deployment.Spec.Strategy)
		})
	}
}

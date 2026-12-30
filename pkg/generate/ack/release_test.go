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
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"

	"github.com/aws-controllers-k8s/code-generator/pkg/generate/ack"
	"github.com/aws-controllers-k8s/code-generator/pkg/metadata"
	"github.com/aws-controllers-k8s/code-generator/pkg/testutil"
)

const legacyMQLease = "ack-mq.services.k8s.aws"

func TestControllerLegacyLeaderElectionID(t *testing.T) {
	model := testutil.NewModelForService(t, "mq")
	controller, err := ack.Controller(model, []string{"testdata/templates", "../../../templates"}, "ack-mq-controller")
	require.NoError(t, err)
	require.NoError(t, controller.Execute())
	main := controller.Executed()["cmd/controller/main.go"]
	require.NotNil(t, main)
	require.Contains(t, main.String(), `flag.String("leader-election-id", "`+legacyMQLease+`",`)
}

func TestHelmLeaderElection(t *testing.T) {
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

	parent := t.TempDir()
	chart := filepath.Join(parent, "charts", "mq-chart")
	require.NoError(t, os.MkdirAll(filepath.Join(chart, "templates"), 0755))
	for _, name := range []string{"Chart.yaml", "values.yaml", "values.schema.json", "templates/_helpers.tpl", "templates/deployment.yaml", "templates/leader-election-role.yaml", "templates/leader-election-role-binding.yaml"} {
		generated := release.Executed()["helm/"+name]
		require.NotNil(t, generated, name)
		require.NoError(t, os.WriteFile(filepath.Join(chart, name), generated.Bytes(), 0644))
	}
	render := func(t *testing.T, source, releaseName, namespace string, overrides ...string) string {
		t.Helper()
		dir := t.TempDir()
		args := []string{"template", releaseName, source, "--namespace", namespace, "--output-dir", dir}
		for _, setting := range overrides {
			args = append(args, "--set", setting)
		}
		output, err := exec.Command(helm, args...).CombinedOutput()
		require.NoError(t, err, "%s", output)
		return dir
	}
	for _, tc := range []struct {
		name, setting, release, namespace, leaseNamespace, lease string
	}{
		{"default", "", "test", "team", "team", "ack.mq.team.test-mq-chart"},
		{"replicas", "deployment.replicas=2", "test", "team", "team", "ack.mq.team.test-mq-chart"},
		{"different release", "", "other", "team", "team", "ack.mq.team.other-mq-chart"},
		{"custom Lease namespace", "leaderElection.namespace=shared", "test", "other", "shared", "ack.mq.other.test-mq-chart"},
		{"legacy", "leaderElection.enabled=true,leaderElection.namespace=shared", "test", "team", "shared", legacyMQLease},
		{"disabled", "leaderElection.enabled=false", "test", "team", "", ""},
		{"null object", "leaderElection=null", "test", "team", "team", "ack.mq.team.test-mq-chart"},
		{"null enabled", "leaderElection.enabled=null", "test", "team", "team", "ack.mq.team.test-mq-chart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := []string{"aws.region=us-west-2"}
			if tc.setting != "" {
				settings = append(settings, tc.setting)
			}
			dir := render(t, chart, tc.release, tc.namespace, settings...)
			checkElectionManifests(t, filepath.Join(dir, "mq-chart", "templates"), tc.leaseNamespace, tc.lease, tc.lease == legacyMQLease)
		})
	}

	t.Run("dependency aliases", func(t *testing.T) {
		const chartYAML = "apiVersion: v2\nname: parent\nversion: 1.0.0\ndependencies:\n" +
			"- {name: mq-chart, version: 1.0.0, alias: blue}\n" +
			"- {name: mq-chart, version: 1.0.0, alias: green}\n"
		require.NoError(t, os.WriteFile(filepath.Join(parent, "Chart.yaml"), []byte(chartYAML), 0644))
		dir := render(t, parent, "test", "team", "blue.aws.region=us-west-2", "green.aws.region=us-west-2")
		for _, alias := range []string{"blue", "green"} {
			checkElectionManifests(t, filepath.Join(dir, "parent", "charts", alias, "templates"), "team", "ack.mq.team.test-"+alias, false)
		}
	})
}

func checkElectionManifests(t *testing.T, dir, leaseNamespace, lease string, legacy bool) {
	t.Helper()
	read := func(name string, obj any) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		require.NoError(t, yaml.Unmarshal(data, obj))
	}
	var deployment appsv1.Deployment
	read("deployment.yaml", &deployment)
	container := deployment.Spec.Template.Spec.Containers[0]
	var idArgs []string
	for _, arg := range container.Args {
		if strings.HasPrefix(arg, "--leader-election-id") {
			idArgs = append(idArgs, arg)
		}
	}
	if lease == "" {
		require.Empty(t, idArgs)
		require.NotContains(t, container.Args, "--enable-leader-election")
		require.NotContains(t, container.Args, "--leader-election-namespace")
		require.NoFileExists(t, filepath.Join(dir, "leader-election-role.yaml"))
		require.NoFileExists(t, filepath.Join(dir, "leader-election-role-binding.yaml"))
		return
	}
	require.Contains(t, container.Args, "--enable-leader-election")
	require.Contains(t, container.Args, "--leader-election-namespace")
	actualNamespace := deployment.Namespace
	for _, env := range container.Env {
		if env.Name == "LEADER_ELECTION_NAMESPACE" && env.Value != "" {
			actualNamespace = env.Value
		}
	}
	require.Equal(t, leaseNamespace, actualNamespace)
	if legacy {
		require.Empty(t, idArgs)
	} else {
		require.Equal(t, []string{"--leader-election-id=" + lease}, idArgs)
	}
	var role rbacv1.Role
	read("leader-election-role.yaml", &role)
	require.Equal(t, leaseNamespace, role.Namespace)
	require.ElementsMatch(t, []rbacv1.PolicyRule{
		{APIGroups: []string{"coordination.k8s.io"}, Resources: []string{"leases"}, Verbs: []string{"create"}},
		{APIGroups: []string{"coordination.k8s.io"}, Resources: []string{"leases"}, ResourceNames: []string{lease}, Verbs: []string{"get", "update"}},
		{APIGroups: []string{""}, Resources: []string{"events"}, Verbs: []string{"create", "patch"}},
	}, role.Rules)
	var binding rbacv1.RoleBinding
	read("leader-election-role-binding.yaml", &binding)
	require.Equal(t, role.Namespace, binding.Namespace)
	require.Equal(t, role.Name, binding.RoleRef.Name)
	require.Equal(t, []rbacv1.Subject{{Kind: "ServiceAccount", Name: deployment.Spec.Template.Spec.ServiceAccountName, Namespace: deployment.Namespace}}, binding.Subjects)
}

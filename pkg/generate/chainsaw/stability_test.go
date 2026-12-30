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

package chainsaw

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStabilityStep(t *testing.T) {
	g := &generator{
		in:     &Inputs{},
		opts:   Options{Service: "ec2", TemplatesDir: "../_templates"},
		report: &Report{},
	}
	s, ok := g.stabilityStep("vpc")
	require.True(t, ok)
	assert.Equal(t, "check-stable", s.Name)
	require.NotNil(t, s.Use)
	assert.Equal(t, "../_templates/assert-stable.yaml", s.Use.Template)
	// The template reads the controller's logs by its Deployment's name
	assert.Equal(t, []binding{{Name: "controller", Value: "ack-ec2-controller"}}, s.Use.With.Bindings)
	assert.Empty(t, g.report.SkippedStability)
}

func TestStabilityStepRequeueOnSuccess(t *testing.T) {
	// A kind's requeue_on_success_seconds beats the controller's default resync
	// period, so the wait has to outlast it
	g := &generator{
		in:               &Inputs{},
		opts:             Options{Service: "sagemaker", TemplatesDir: "../_templates"},
		report:           &Report{},
		requeueOnSuccess: 300,
	}
	s, ok := g.stabilityStep("training-job")
	require.True(t, ok)
	assert.Equal(t, []binding{
		{Name: "controller", Value: "ack-sagemaker-controller"},
		{Name: "wait", Value: 360},
	}, s.Use.With.Bindings)
}

func TestReconcileWait(t *testing.T) {
	for _, tc := range []struct {
		requeueOnSuccess, want int
	}{
		{0, defaultReconcileWait},
		// A period the default wait already covers
		{10, defaultReconcileWait},
		{30, defaultReconcileWait},
		{31, 91},
		{300, 360},
	} {
		assert.Equal(t, tc.want, reconcileWait(tc.requeueOnSuccess), "requeue_on_success_seconds %d", tc.requeueOnSuccess)
	}
}

func TestStabilityStepSkipped(t *testing.T) {
	g := &generator{
		in: &Inputs{Skip: Skip{Stability: map[string]string{
			"instance": "unset blockDeviceMappings differs from AWS on every reconcile, issue #126",
		}}},
		report: &Report{},
	}
	_, ok := g.stabilityStep("instance")
	assert.False(t, ok)
	assert.Equal(t, []string{
		"instance: unset blockDeviceMappings differs from AWS on every reconcile, issue #126",
	}, g.report.SkippedStability)
	// Another test still gets the check
	_, ok = g.stabilityStep("instance-monitoring")
	assert.True(t, ok)
}

func TestCheckStabilitySkips(t *testing.T) {
	g := &generator{in: &Inputs{Skip: Skip{Stability: map[string]string{"launch-template-minimal": "issue #127"}}}}
	require.NoError(t, g.checkStabilitySkips(skipTests("")))

	// The adoption test has no stability check, so skipping it is a mistake
	g.in.Skip.Stability = map[string]string{"launch-template-adoption": "issue #127"}
	err := g.checkStabilitySkips(skipTests(""))
	require.Error(t, err)
	assert.ErrorContains(t, err, `skip.stability "launch-template-adoption" isn't one of this resource's lifecycle tests (launch-template, launch-template-minimal)`)
}

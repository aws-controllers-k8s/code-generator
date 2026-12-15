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

	"github.com/aws-controllers-k8s/code-generator/pkg/model"
)

func TestLoadInputsInvalidOnItsOwn(t *testing.T) {
	in, err := loadInputs(t, `
create: {a: 1}
invalid:
  spec: {a: bad}
  message: m
`)
	require.NoError(t, err)
	require.Len(t, in.Invalid, 1)
	assert.Equal(t, "", in.Invalid[0].Name)
	assert.Equal(t, "ACK.Terminal", in.Invalid[0].conditionType())
	assert.Equal(t, "nat-gateway-invalid", in.Invalid[0].crName("nat-gateway"))
}

func TestLoadInputsInvalidList(t *testing.T) {
	in, err := loadInputs(t, `
create: {a: 1}
invalid:
- name: malformed
  spec: {a: bad}
  message: m
- name: missing-bucket
  spec: {a: gone}
  message: does not exist
  condition: Recoverable
`)
	require.NoError(t, err)
	require.Len(t, in.Invalid, 2)
	assert.Equal(t, "nat-gateway-invalid-malformed", in.Invalid[0].crName("nat-gateway"))
	assert.Equal(t, "ACK.Terminal", in.Invalid[0].conditionType())
	assert.Equal(t, "ACK.Recoverable", in.Invalid[1].conditionType())
}

func TestLoadInputsBadInvalid(t *testing.T) {
	for name, invalid := range map[string]string{
		"unnamed, with another": `[{spec: {a: 1}, message: m}, {name: b, spec: {a: 2}, message: m}]`,
		"bad name":              `[{name: Bad, spec: {a: 1}, message: m}]`,
		"duplicate":             `[{name: a, spec: {a: 1}, message: m}, {name: a, spec: {a: 2}, message: m}]`,
		"no spec":               `[{name: a, message: m}]`,
		"no message":            `[{name: a, spec: {a: 1}}]`,
		"unknown condition":     `[{name: a, spec: {a: 1}, message: m, condition: Failed}]`,
	} {
		_, err := loadInputs(t, "create: {a: 1}\ninvalid: "+invalid+"\n")
		assert.Error(t, err, name)
	}
	// Both CRs would be <test>-invalid-x
	_, err := loadInputs(t, `
create: {a: 1}
variants:
- {name: invalid-x, create: {a: 2}}
invalid:
- {name: x, spec: {a: 1}, message: m}
`)
	assert.Error(t, err)
}

func TestInvalidMessageBinding(t *testing.T) {
	terminal := InvalidInput{Spec: map[string]interface{}{"a": 1}, Message: "m"}
	recoverable := InvalidInput{Spec: map[string]interface{}{"a": 1}, Message: "m", Condition: "Recoverable"}
	// One Terminal spec on its own keeps its binding's name
	assert.Equal(t, "terminalMessage", invalidMessageBinding([]InvalidInput{terminal}, 0))
	assert.Equal(t, "invalidMessage1", invalidMessageBinding([]InvalidInput{recoverable}, 0))
	both := []InvalidInput{terminal, recoverable}
	assert.Equal(t, "invalidMessage1", invalidMessageBinding(both, 0))
	assert.Equal(t, "invalidMessage2", invalidMessageBinding(both, 1))
}

func TestInvalidOperations(t *testing.T) {
	g := &generator{
		crd:        &model.CRD{Kind: "FlowLog"},
		apiVersion: "ec2.services.k8s.aws/v1alpha1",
		name:       "flow-log",
		in:         &Inputs{},
		files:      map[string][]byte{},
	}
	invalid := []InvalidInput{
		{Name: "bad-type", Spec: map[string]interface{}{"resourceType": "Bad"}, Message: "InvalidParameterValue"},
		{Name: "missing-bucket", Spec: map[string]interface{}{"resourceType": "VPC"}, Message: "does not exist", Condition: "Recoverable"},
	}
	ops := g.invalidOperations(invalid, 1)
	require.Len(t, ops, 2)
	assert.Equal(t, "Create a FlowLog with invalid spec missing-bucket", ops[0].Description)
	require.NotNil(t, ops[0].Apply)
	assert.Equal(t, "flow-log-invalid-missing-bucket.yaml", ops[0].Apply.File)
	assert.Contains(t, g.files, "flow-log-invalid-missing-bucket.yaml")
	assert.Equal(t, "Check invalid spec missing-bucket's FlowLog is Recoverable", ops[1].Description)
	require.NotNil(t, ops[1].Assert)
	res, ok := ops[1].Assert.Resource.(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, map[string]interface{}{"name": "flow-log-invalid-missing-bucket"}, res["metadata"])
	assert.Equal(t, map[string]interface{}{
		"(conditions[?type == 'ACK.Recoverable'])": []interface{}{map[string]interface{}{
			"status":                                "True",
			"(contains(message, $invalidMessage2))": true,
		}},
	}, res["status"])

	// One unnamed Terminal spec reads as it always has
	ops = g.invalidOperations([]InvalidInput{{Spec: map[string]interface{}{"a": 1}, Message: "m"}}, 0)
	assert.Equal(t, "Create a FlowLog with an invalid spec", ops[0].Description)
	assert.Equal(t, "flow-log-invalid.yaml", ops[0].Apply.File)
	assert.Equal(t, "Check the invalid FlowLog is Terminal", ops[1].Description)
}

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

	ackgenconfig "github.com/aws-controllers-k8s/code-generator/pkg/config"
)

func TestCustomCodeLines(t *testing.T) {
	fields := map[string]*ackgenconfig.FieldConfig{
		"ingressRules": {Compare: &ackgenconfig.CompareFieldConfig{IsIgnored: true}},
		"egressRules":  {Compare: &ackgenconfig.CompareFieldConfig{IsIgnored: true}},
		"rules":        {CustomField: &ackgenconfig.CustomFieldConfig{}},
		"tags":         {CustomSync: &ackgenconfig.CustomSyncConfig{}},
		// Config that hands the field to no hand-written code isn't reported
		"name": {IsImmutable: true},
	}
	got := customCodeLines(
		"customUpdateSecurityGroup",
		[]string{"sdk_file_end", "sdk_read_many_post_set_output", "delta_post_compare", "sdk_create_post_build_request", "delta_pre_compare"},
		fields,
		map[string]bool{"ingressRules": true, "tags": true},
		map[string]bool{"ingressRules": true},
	)
	assert.Equal(t, []string{
		"updates go through customUpdateSecurityGroup, not the generated update",
		// Grouped by what they change, in a fixed order; sdk_file_end only
		// adds functions, so it's left out
		"hooks change the spec's comparison with AWS (the stability check covers it): delta_post_compare, delta_pre_compare",
		"hooks change what's read back from AWS: sdk_read_many_post_set_output",
		"hooks change the create: sdk_create_post_build_request",
		"egressRules: compare.is_ignored: the generated comparison leaves it out, so a hook compares it, or nothing does; the inputs never set it",
		"ingressRules: compare.is_ignored: the generated comparison leaves it out, so a hook compares it, or nothing does; the inputs set it and change it",
		"rules: custom_field: not in the API, so hand-written code sets it and reads it back; the inputs never set it",
		"tags: custom_sync: hand-written code syncs it; the inputs set it, but no update changes it",
	}, got)
}

func TestCustomCodeLinesNone(t *testing.T) {
	assert.Empty(t, customCodeLines("", nil, nil, nil, nil))
}

func TestInputFields(t *testing.T) {
	in := &Inputs{
		Create:  map[string]interface{}{"cidrBlocks": []interface{}{"10.0.0.0/16"}},
		Updates: []map[string]interface{}{{"tags": nil}},
		Variants: []Variant{{
			Name:    "attached",
			Create:  map[string]interface{}{"vpcRefs": nil},
			Updates: []map[string]interface{}{{"routeTableRefs": nil}},
		}},
	}
	refs := map[string]refTarget{
		"vpcRefs":        {concrete: "vpc", list: true},
		"routeTableRefs": {concrete: "routeTables", list: true},
	}
	created, updated := inputFields(in, refs)
	// A variant's fields count, and a reference sets the field it fills
	assert.Equal(t, map[string]bool{"cidrBlocks": true, "vpcRefs": true, "vpc": true}, created)
	assert.Equal(t, map[string]bool{"tags": true, "routeTableRefs": true, "routeTables": true}, updated)
}

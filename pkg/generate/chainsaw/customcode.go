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
	"fmt"
	"sort"
	"strings"

	ackgenconfig "github.com/aws-controllers-k8s/code-generator/pkg/config"
)

// customCode returns the report's hand-written code: what the model doesn't
// describe, so the generated tests only exercise it as far as the inputs do.
func (g *generator) customCode() []string {
	var hooks []string
	if rc := g.crd.Config().GetResourceConfig(g.crd.Names.Original); rc != nil {
		for h := range rc.Hooks {
			hooks = append(hooks, h)
		}
	}
	fields := map[string]*ackgenconfig.FieldConfig{}
	for name, f := range g.specFieldsByJSON() {
		if f.FieldConfig != nil {
			fields[name] = f.FieldConfig
		}
	}
	created, updated := inputFields(g.in, g.aws.refs)
	return customCodeLines(g.crd.CustomUpdateMethodName(), hooks, fields, created, updated)
}

// inputFields returns the JSON names of the fields the inputs set at create,
// in Create or a variant's, and in an update. A reference sets the field it
// fills too, e.g. vpcRefs sets vpc.
func inputFields(in *Inputs, refs map[string]refTarget) (created, updated map[string]bool) {
	created, updated = map[string]bool{}, map[string]bool{}
	creates := []map[string]interface{}{in.Create}
	updates := append([]map[string]interface{}{}, in.Updates...)
	for _, v := range in.Variants {
		creates = append(creates, v.Create)
		updates = append(updates, v.Updates...)
	}
	mark := func(set map[string]bool, specs []map[string]interface{}) {
		for _, spec := range specs {
			for k := range spec {
				set[k] = true
				if t, ok := refs[k]; ok {
					set[t.concrete] = true
				}
			}
		}
	}
	mark(created, creates)
	mark(updated, updates)
	return created, updated
}

// hookKinds groups a resource's hooks by what they change, by name prefix,
// in the order the report lists them. Hooks not listed, e.g. sdk_file_end,
// which only adds functions, aren't reported.
var hookKinds = []struct{ prefix, what string }{
	{"delta_", "the spec's comparison with AWS (the stability check covers it)"},
	{"sdk_read_", "what's read back from AWS"},
	{"sdk_find_", "what's read back from AWS"},
	{"sdk_get_attributes_", "what's read back from AWS"},
	{"late_initialize_", "late initialization"},
	{"sdk_create_", "the create"},
	{"sdk_update_", "the update"},
	{"sdk_delete_", "the delete"},
	{"references_", "reference resolution"},
	{"pre_populate_resource_from_annotation", "adoption"},
	{"post_populate_resource_from_annotation", "adoption"},
}

// customCodeLines lists a resource's hand-written code: its custom update
// method, its hooks by what they change, and its spec fields whose config
// hands them to hand-written code, each with how far the inputs exercise it.
// created and updated are the JSON names of the fields the inputs set at
// create and change in an update.
func customCodeLines(
	customUpdate string,
	hooks []string,
	fields map[string]*ackgenconfig.FieldConfig,
	created, updated map[string]bool,
) []string {
	var out []string
	if customUpdate != "" {
		out = append(out, fmt.Sprintf("updates go through %s, not the generated update", customUpdate))
	}
	byWhat := map[string][]string{}
	for _, h := range hooks {
		for _, k := range hookKinds {
			if !strings.HasPrefix(h, k.prefix) {
				continue
			}
			byWhat[k.what] = append(byWhat[k.what], h)
			break
		}
	}
	// In hookKinds' order, so the report doesn't change from run to run
	for _, k := range hookKinds {
		hs, ok := byWhat[k.what]
		if !ok {
			continue
		}
		sort.Strings(hs)
		out = append(out, fmt.Sprintf("hooks change %s: %s", k.what, strings.Join(hs, ", ")))
		delete(byWhat, k.what)
	}

	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fc := fields[name]
		var why string
		switch {
		case fc.CustomField != nil:
			why = "custom_field: not in the API, so hand-written code sets it and reads it back"
		case fc.CustomSync != nil:
			why = "custom_sync: hand-written code syncs it"
		case fc.Compare != nil && fc.Compare.IsIgnored:
			why = "compare.is_ignored: the generated comparison leaves it out, so a hook compares it, or nothing does"
		default:
			continue
		}
		out = append(out, fmt.Sprintf("%s: %s; %s", name, why, exercised(created[name], updated[name])))
	}
	return out
}

// exercised says how far the inputs exercise a field.
func exercised(created, updated bool) string {
	switch {
	case created && updated:
		return "the inputs set it and change it"
	case created:
		return "the inputs set it, but no update changes it"
	case updated:
		return "only an update sets it"
	default:
		return "the inputs never set it"
	}
}

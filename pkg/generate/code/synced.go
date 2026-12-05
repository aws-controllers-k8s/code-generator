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

package code

import (
	"fmt"
	"strings"

	ackgenconfig "github.com/aws-controllers-k8s/code-generator/pkg/config"
	"github.com/aws-controllers-k8s/code-generator/pkg/fieldpath"
	"github.com/aws-controllers-k8s/code-generator/pkg/model"

	awssdkmodel "github.com/aws-controllers-k8s/code-generator/pkg/api"
)

// ResourceIsSynced returns the Go code that verifies whether a resource is synced or
// not. This code is generated using ack-generate configuration.
// See ack-generate/pkg/config.SyncedConfiguration.
//
//	Sample output:
//
//		candidates0 := []string{"AVAILABLE", "ACTIVE"}
//		if !ackutil.InStrings(*r.ko.Status.TableStatus, candidates0) {
//			return false, nil
//		}
//		if r.ko.Spec.ProvisionedThroughput == nil {
//			return false, nil
//		}
//		if r.ko.Spec.ProvisionedThroughput.ReadCapacityUnits == nil {
//			return false, nil
//		}
//		candidates1 := []int{0, 10}
//		if !ackutil.InStrings(*r.ko.Spec.ProvisionedThroughput.ReadCapacityUnits, candidates1) {
//			return false, nil
//		}
//		candidates2 := []int{0}
//		if !ackutil.InStrings(*r.ko.Status.ItemCount, candidates2) {
//			return false, nil
//		}
func ResourceIsSynced(
	cfg *ackgenconfig.Config,
	r *model.CRD,
	// resource variable name
	resVarName string,
	// Number of levels of indentation to use
	indentLevel int,
) (string, error) {
	out := "\n"
	resConfig := cfg.GetResourceConfig(r.Names.Original)
	if resConfig == nil || resConfig.Synced == nil || len(resConfig.Synced.When) == 0 {
		return out, nil
	}

	for _, condCfg := range resConfig.Synced.When {
		if condCfg.Path == nil || *condCfg.Path == "" {
			return "", fmt.Errorf(
				"resource %q: received an empty sync condition path — 'SyncCondition.Path' must be provided",
				r.Names.Original,
			)
		}
		if len(condCfg.In) == 0 && len(condCfg.NotIn) == 0 {
			return "", fmt.Errorf(
				"resource %q, path %q: one of 'SyncCondition.In' or 'SyncCondition.NotIn' must be provided",
				r.Names.Original, *condCfg.Path,
			)
		}
		if condCfg.In != nil && condCfg.NotIn != nil {
			return "", fmt.Errorf(
				"resource %q, path %q: only one of 'SyncCondition.In' and 'SyncCondition.NotIn' may be set",
				r.Names.Original, *condCfg.Path,
			)
		}
		fp := fieldpath.FromString(*condCfg.Path)
		field, err := getTopLevelField(r, *condCfg.Path)
		if err != nil {
			return "", fmt.Errorf(
				"resource %q: cannot find top-level field for path %q: %w",
				r.Names.Original, *condCfg.Path, err,
			)
		}
		candidatesVarName := fmt.Sprintf("%sCandidates", field.Names.CamelLower)
		if fp.Size() == 2 {
			s, err := scalarFieldEqual(resVarName, candidatesVarName, field.ShapeRef.GoTypeElem(), condCfg)
			if err != nil {
				return "", err
			}
			out += s
		} else {
			s, err := fieldPathSafeEqual(resVarName, candidatesVarName, field, condCfg)
			if err != nil {
				return "", err
			}
			out += s
		}
	}

	return out, nil
}

func getTopLevelField(r *model.CRD, fieldPath string) (*model.Field, error) {
	fp := fieldpath.FromString(fieldPath)
	if fp.Size() < 2 {
		return nil, fmt.Errorf("fieldPath must contain at least two elements, received: %s", fieldPath)
	}

	head := fp.PopFront()
	fieldName := fp.PopFront()
	switch head {
	case "Spec":
		field, ok := r.Fields[fieldName]
		if !ok {
			return nil, fmt.Errorf("field not found in Spec: %v", fieldName)
		}
		return field, nil
	case "Status":
		field, ok := r.Fields[fieldName]
		if !ok {
			return nil, fmt.Errorf("field not found in Status: %v", fieldName)
		}
		return field, nil
	default:
		return nil, fmt.Errorf("fieldPath must start with 'Spec' or 'Status', received: %v", head)
	}
}

// scalarFieldEqual returns Go code that compares a scalar field to a given set of values.
func scalarFieldEqual(
	resVarName string,
	candidatesVarName string,
	goType string,
	condCfg ackgenconfig.SyncedCondition,
) (string, error) {
	out := ""
	fieldPath := fmt.Sprintf("%s.%s", resVarName, *condCfg.Path)
	// if r.ko.Status.Status == nil
	out += fmt.Sprintf("\tif %s == nil {\n", fieldPath)
	// return false, nil
	out += "\t\treturn false, nil\n"
	// }
	out += "\t}\n"
	values, negate := condCfg.In, "!"
	if condCfg.NotIn != nil {
		values, negate = condCfg.NotIn, ""
	}
	valuesSlice := ""
	switch goType {
	case "string":
		// []string{"AVAILABLE", "ACTIVE"}
		valuesSlice = fmt.Sprintf("[]string{\"%s\"}", strings.Join(values, "\", \""))
	case "int64", "PositiveLongObject", "Long":
		// []int64{1, 2}
		valuesSlice = fmt.Sprintf("[]int{%s}", strings.Join(values, ", "))
	case "bool":
		// []bool{false}
		valuesSlice = fmt.Sprintf("[]bool{%s}", values)
	default:
		return "", fmt.Errorf(
			"unsupported type %q in sync condition for path %q",
			goType, *condCfg.Path,
		)
	}

	// candidates1 := []string{"AVAILABLE", "ACTIVE"}
	out += fmt.Sprintf(
		"\t%s := %v\n",
		candidatesVarName,
		valuesSlice,
	)
	// 	if !ackutil.InStrings(*r.ko.Status.State, candidates1) {
	// or, for a not_in condition,
	// 	if ackutil.InStrings(*r.ko.Status.State, candidates1) {
	out += fmt.Sprintf(
		"\tif %sackutil.InStrings(*%s, %s) {\n",
		negate,
		fieldPath,
		candidatesVarName,
	)

	// return false, nil
	out += "\t\treturn false, nil\n"
	// }
	out += "\t}\n"
	return out, nil
}

// fieldPathSafeEqual returns go code that safely compares a resource field to value
func fieldPathSafeEqual(
	resVarName string,
	candidatesVarName string,
	field *model.Field,
	condCfg ackgenconfig.SyncedCondition,
) (string, error) {
	out := ""
	// parts[0] is Spec or Status and parts[1] is the top-level field. Each
	// later part names a member of the shape before it.
	parts := strings.Split(*condCfg.Path, ".")

	// IterShapeRefs matches the first part of the path against the name of
	// the shape it starts from. A top-level field's shape name can differ
	// from the field name (the ELBv2 LoadBalancer field State has the shape
	// LoadBalancerState), so the walk starts from the shape name.
	shapesPath := strings.Join(append([]string{field.ShapeRef.ShapeName}, parts[2:]...), ".")
	shapes := fieldpath.FromString(shapesPath).IterShapeRefs(field.ShapeRef)

	subFieldPath := fmt.Sprintf("%s.%s", resVarName, parts[0])
	for index, shape := range shapes {
		if shape == nil {
			return "", fmt.Errorf(
				"cannot find a shape for %q in sync condition path %q",
				parts[index+1], *condCfg.Path,
			)
		}
		if index == len(shapes)-1 {
			// We would check for nil in scalarFieldEqual method so no need to loop anymore
			break
		}
		// The generated code names fields as the path does, not by shape name.
		subFieldPath += "." + parts[index+1]
		// if r.ko.Spec.ProvisionedThroughput == nil
		out += fmt.Sprintf("\tif %s == nil {\n", subFieldPath)
		// return false, nil
		out += "\t\treturn false, nil\n"
		// }
		out += "\t}\n"
	}
	s, err := scalarFieldEqual(resVarName, candidatesVarName, shapes[len(shapes)-1].GoTypeElem(), condCfg)
	if err != nil {
		return "", err
	}
	out += s
	return out, nil
}

func fieldPathContainsMapOrArray(fieldPath string, shapeRef *awssdkmodel.ShapeRef) bool {
	fp := fieldpath.FromString(fieldPath)
	sr := fp.ShapeRef(shapeRef)

	if sr == nil {
		return false
	}
	if sr.ShapeName == "map" || sr.ShapeName == "list" {
		return true
	}
	if sr.ShapeName == "structure" {
		fieldName := fp.PopFront()
		return fieldPathContainsMapOrArray(fp.Copy().At(1), sr.Shape.MemberRefs[fieldName])
	}
	return false
}

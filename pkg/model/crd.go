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

package model

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	awssdkmodel "github.com/aws-controllers-k8s/code-generator/pkg/api"
	"github.com/aws-controllers-k8s/pkg/names"
	"github.com/gertd/go-pluralize"

	ackgenconfig "github.com/aws-controllers-k8s/code-generator/pkg/config"
	"github.com/aws-controllers-k8s/code-generator/pkg/fieldpath"
	"github.com/aws-controllers-k8s/code-generator/pkg/util"
)

// Ops are the CRUD operations controlling a particular resource
type Ops struct {
	Create        *awssdkmodel.Operation
	ReadOne       *awssdkmodel.Operation
	ReadMany      *awssdkmodel.Operation
	Update        *awssdkmodel.Operation
	Delete        *awssdkmodel.Operation
	GetAttributes *awssdkmodel.Operation
	SetAttributes *awssdkmodel.Operation
}

// IterOps returns a slice of Operations for a resource
func (ops Ops) IterOps() []*awssdkmodel.Operation {
	res := []*awssdkmodel.Operation{}
	if ops.Create != nil {
		res = append(res, ops.Create)
	}
	if ops.ReadOne != nil {
		res = append(res, ops.ReadOne)
	}
	if ops.ReadMany != nil {
		res = append(res, ops.ReadMany)
	}
	if ops.Update != nil {
		res = append(res, ops.Update)
	}
	if ops.Delete != nil {
		res = append(res, ops.Delete)
	}
	return res
}

// CRD describes a single top-level resource in an AWS service API
type CRD struct {
	sdkAPI *SDKAPI
	cfg    *ackgenconfig.Config
	docCfg *ackgenconfig.DocumentationConfig
	Names  names.Names
	Kind   string
	Plural string
	// Ops are the CRUD operations controlling this resource
	Ops Ops
	// additionalPrinterColumns is an array of PrinterColumn objects
	// representing the printer column settings for the CRD
	additionalPrinterColumns []*PrinterColumn
	// SpecFields is a map, keyed by the **original SDK member name** of
	// Field objects representing those fields in the CRD's Spec struct
	// field.
	SpecFields map[string]*Field
	// StatusFields is a map, keyed by the **original SDK member name** of
	// Field objects representing those fields in the CRD's Status struct
	// field. Note that there are no fields in StatusFields that are also in
	// SpecFields.
	StatusFields map[string]*Field
	// Fields is a map, keyed by the **renamed/normalized field path**, of
	// Field objects representing a field in the CRD's Spec or Status objects.
	Fields map[string]*Field
	// TypeImports is a map, keyed by an import string, with the map value
	// being the import alias
	TypeImports map[string]string
	// ShortNames represent the CRD list of aliases. Short names allow shorter
	// strings to match a CR on the CLI.
	ShortNames []string
}

// Config returns a pointer to the generator config
func (r *CRD) Config() *ackgenconfig.Config {
	return r.cfg
}

// GetStorageVersion returns the configured storage API version for the CRD, or
// the specified default version.
func (r *CRD) GetStorageVersion(defaultVersion string) (string, error) {
	apiVersions := r.cfg.GetAPIVersions(r.Names.Original)
	// if not configured
	if len(apiVersions) == 0 {
		return defaultVersion, nil
	}

	for _, v := range apiVersions {
		if v.Storage != nil && *v.Storage {
			return v.Name, nil
		}
	}
	return "", fmt.Errorf("exactly one configured version must be marked as the storage version for the %q CRD",
		r.Names.Original)
}

// SDKAPIPackageName returns the aws-sdk-go package name used for this
// resource's API
func (r *CRD) SDKAPIPackageName() string {
	return r.sdkAPI.API.PackageName()
}

// TypeRenames returns a map of original type name to renamed name (some
// type definition names conflict with generated names)
func (r *CRD) TypeRenames() map[string]string {
	return r.sdkAPI.GetTypeRenames(r.cfg)
}

// Documentation returns the base documentation string for the API formatted as
// a Go code comment block
func (r *CRD) Documentation() string {
	docString := fmt.Sprintf("// %sSpec defines the desired state of %s.", r.Names.Original, r.Names.Original)
	shape, ok := r.sdkAPI.API.Shapes[r.Names.Original]
	if ok {
		// Separate with a double newline to force a newline in the CRD base
		docString += "\n//\n" + shape.Documentation
	}
	return docString
}

// Note returns the resource-level documentation note if one is configured,
// otherwise returns an empty string.
func (r *CRD) Note() string {
	if r.docCfg == nil {
		return ""
	}
	resourceConfig, exists := r.docCfg.Resources[r.Names.Camel]
	if !exists || resourceConfig.Note == nil {
		return ""
	}
	return *resourceConfig.Note
}

// HasShapeAsMember returns true if the supplied Shape name appears in *any*
// payload shape of *any* Operation for the resource. It recurses down through
// the resource's Operation Input and Output shapes and their member shapes
// looking for a shape with the supplied name
func (r *CRD) HasShapeAsMember(toFind string) bool {
	for _, op := range r.Ops.IterOps() {
		if op.InputRef.Shape != nil {
			inShape := op.InputRef.Shape
			for _, memberShapeRef := range inShape.MemberRefs {
				if shapeHasMember(memberShapeRef.Shape, toFind) {
					return true
				}
			}
		}
		if op.OutputRef.Shape != nil {
			outShape := op.OutputRef.Shape
			for _, memberShapeRef := range outShape.MemberRefs {
				if shapeHasMember(memberShapeRef.Shape, toFind) {
					return true
				}
			}
		}
	}
	for _, field := range r.SpecFields {
		if field.ShapeRef != nil && shapeHasMember(field.ShapeRef.Shape, toFind) {
			return true
		}
	}
	for _, field := range r.StatusFields {
		if field.ShapeRef != nil && shapeHasMember(field.ShapeRef.Shape, toFind) {
			return true
		}
	}
	return false
}

func shapeHasMember(shape *awssdkmodel.Shape, toFind string) bool {
	if shape.ShapeName == toFind {
		return true
	}
	switch shape.Type {
	case "structure":
		for _, memberShapeRef := range shape.MemberRefs {
			if shapeHasMember(memberShapeRef.Shape, toFind) {
				return true
			}
		}
	case "list":
		return shapeHasMember(shape.MemberRef.Shape, toFind)
	case "map":
		return shapeHasMember(shape.ValueRef.Shape, toFind)
	}
	return false
}

// AddSpecField adds a new Field of a given name and shape into the Spec
// field of a CRD
func (r *CRD) AddSpecField(
	memberNames names.Names,
	shapeRef *awssdkmodel.ShapeRef,
) error {
	fPath := memberNames.Camel
	fConfig := r.cfg.GetFieldConfigByPath(r.Names.Original, fPath)
	f, err := NewField(r, fPath, memberNames, shapeRef, fConfig)
	if err != nil {
		return fmt.Errorf("resource %q, field %q: %w", r.Names.Original, fPath, err)
	}
	if fConfig != nil && fConfig.Print != nil {
		if err := r.addSpecPrintableColumn(f); err != nil {
			return err
		}
	}
	r.SpecFields[memberNames.Original] = f
	r.Fields[fPath] = f

	// If this field has a ReferencesConfig, Add the new
	// Reference field inside Spec as well
	if fConfig != nil && fConfig.References != nil {
		referenceFieldNames, err := f.GetReferenceFieldName()
		if err != nil {
			return fmt.Errorf("resource %q, field %q: %w", r.Names.Original, fPath, err)
		}
		rf := NewReferenceField(r, referenceFieldNames, shapeRef)
		r.SpecFields[referenceFieldNames.Original] = rf
		r.Fields[referenceFieldNames.Camel] = rf
	}
	return nil
}

// AddStatusField adds a new Field of a given name and shape into the Status
// field of a CRD
func (r *CRD) AddStatusField(
	memberNames names.Names,
	shapeRef *awssdkmodel.ShapeRef,
) error {
	fPath := memberNames.Camel
	fConfig := r.cfg.GetFieldConfigByPath(r.Names.Original, fPath)
	f, err := NewField(r, fPath, memberNames, shapeRef, fConfig)
	if err != nil {
		return fmt.Errorf("resource %q, field %q: %w", r.Names.Original, fPath, err)
	}
	if fConfig != nil && fConfig.Print != nil {
		if err := r.addStatusPrintableColumn(f); err != nil {
			return err
		}
	}
	r.StatusFields[memberNames.Original] = f
	r.Fields[fPath] = f
	return nil
}

// AddTypeImport adds an entry in the CRD's TypeImports map for an import line
// and optional alias
func (r *CRD) AddTypeImport(
	packagePath string,
	alias string,
) {
	if r.TypeImports == nil {
		r.TypeImports = map[string]string{}
	}
	r.TypeImports[packagePath] = alias
}

// SpecFieldNames returns a sorted slice of field names for the Spec fields
func (r *CRD) SpecFieldNames() []string {
	res := make([]string, 0, len(r.SpecFields))
	for fieldName := range r.SpecFields {
		res = append(res, fieldName)
	}
	sort.Strings(res)
	return res
}

// StatusFieldNames returns a sorted slice of field names for the Status fields
func (r *CRD) StatusFieldNames() []string {
	res := make([]string, 0, len(r.StatusFields))
	for fieldName := range r.StatusFields {
		res = append(res, fieldName)
	}
	sort.Strings(res)
	return res
}

// SortedTypeImportPaths returns the type import paths in sorted order.
func (r *CRD) SortedTypeImportPaths() []string {
	paths := make([]string, 0, len(r.TypeImports))
	for p := range r.TypeImports {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// UnpacksAttributesMap returns true if the underlying API has
// Get{Resource}Attributes/Set{Resource}Attributes API calls that map real,
// schema'd fields to a raw `map[string]*string` for this resource (see SNS and
// SQS APIs)
func (r *CRD) UnpacksAttributesMap() bool {
	return r.cfg.ResourceContainsAttributesMap(r.Names.Original)
}

// CompareIgnoredFields returns the list of fields compare logic should ignore
func (r *CRD) CompareIgnoredFields() []string {
	return r.cfg.GetCompareIgnoredFieldPaths(r.Names.Original)
}

// CustomSyncFields returns the CRD's top-level Spec fields that are configured
// with `custom_sync`, in a deterministic order.
//
// Such fields are not reconciled by the resource's Update operation. Instead,
// the code generator emits boilerplate into sdkUpdate that invokes a
// hand-written sync function for each of them, and marks the resource unsynced
// after create so that a follow-up reconcile applies them. See
// ackgenconfig.CustomSyncConfig.
//
// `custom_sync` is only supported on top-level Spec fields. Configuring it on a
// nested or Status field is rejected during model construction, so this method
// does not need to filter those out.
func (r *CRD) CustomSyncFields() []*Field {
	res := []*Field{}
	// SpecFieldNames is sorted, which keeps generated output stable.
	for _, fieldName := range r.SpecFieldNames() {
		f := r.SpecFields[fieldName]
		if f.FieldConfig != nil && f.FieldConfig.CustomSync != nil {
			res = append(res, f)
		}
	}
	return res
}

// HasCustomSyncFields returns true if any of the CRD's Spec fields is
// configured with `custom_sync`.
func (r *CRD) HasCustomSyncFields() bool {
	return len(r.CustomSyncFields()) > 0
}

// SetAttributesSingleAttribute returns true if the supplied resource name has
// a SetAttributes operation that only actually changes a single attribute at a
// time. See: SNS SetTopicAttributes API call, which is entirely different from
// the SNS SetPlatformApplicationAttributes API call, which sets multiple
// attributes at once. :shrug:
func (r *CRD) SetAttributesSingleAttribute() bool {
	return r.cfg.ResourceSetsSingleAttribute(r.Names.Original)
}

// UnpackAttributes grabs instructions about fields that are represented in the
// AWS API as a `map[string]*string` but are actually real, schema'd fields and
// adds Field definitions for those fields.
func (r *CRD) UnpackAttributes() error {
	if !r.cfg.ResourceContainsAttributesMap(r.Names.Original) {
		return nil
	}
	fieldConfigs := r.cfg.GetFieldConfigs(r.Names.Original)
	for fieldName, fieldConfig := range fieldConfigs {
		if !fieldConfig.IsAttribute {
			continue
		}
		if r.IsPrimaryARNField(fieldName) {
			// ignore since this is handled by Status.ACKResourceMetadata.ARN
			continue
		}
		fieldNames := names.New(fieldName)
		fPath := fieldNames.Camel

		// Reuse existing ShapeRef if field was already processed from AWS SDK model
		// This preserves documentation that would otherwise be lost with nil ShapeRef
		var shapeRefToUse *awssdkmodel.ShapeRef = nil
		if existingField, exists := r.Fields[fPath]; exists && existingField.ShapeRef != nil {
			shapeRefToUse = existingField.ShapeRef
		}

		f, err := NewField(r, fPath, fieldNames, shapeRefToUse, fieldConfig)
		if err != nil {
			return fmt.Errorf("resource %q, attribute field %q: %w", r.Names.Original, fieldName, err)
		}
		if !fieldConfig.IsReadOnly {
			r.SpecFields[fieldName] = f
		} else {
			r.StatusFields[fieldName] = f
		}
		r.Fields[fPath] = f
	}
	return nil
}

// IsPrimaryARNField returns true if the supplied field name is likely the resource's
// ARN identifier field.
func (r *CRD) IsPrimaryARNField(fieldName string) bool {
	if !r.cfg.IncludeACKMetadata {
		return false
	}
	fieldConfigs := r.cfg.GetFieldConfigs(r.Names.Original)
	for fName, fConfig := range fieldConfigs {
		if fConfig.IsARN {
			return strings.EqualFold(fieldName, fName)
		}
	}
	return strings.EqualFold(fieldName, "arn") ||
		strings.EqualFold(fieldName, r.Names.Original+"arn")
}

// IsSecretField returns true if the supplied field *path* refers to a Field
// that is a SecretKeyReference
func (r *CRD) IsSecretField(path string) bool {
	fConfig := r.cfg.GetFieldConfigByPath(r.Names.Original, path)
	if fConfig != nil {
		return fConfig.IsSecret
	}
	return false
}

// OmitUnchangedFieldsOnUpdate returns whether the controller needs to omit
// unchanged fields from an update request or not.
func (r *CRD) OmitUnchangedFieldsOnUpdate() bool {
	if r.Config() == nil {
		return false
	}
	rConfig, found := r.Config().Resources[r.Names.Original]
	if found {
		if rConfig.UpdateOperation != nil {
			return rConfig.UpdateOperation.OmitUnchangedFields
		}
	}
	return false
}

// OnlySetChangedFieldsOnUpdate returns whether the controller needs to ensure that
// only values included in the delta are updated based on the Update operation's response.
func (r *CRD) OnlySetChangedFieldsOnUpdate() bool {
	if r.Config() == nil {
		return false
	}
	rConfig, found := r.Config().Resources[r.Names.Original]
	if found {
		if rConfig.UpdateOperation != nil {
			return rConfig.UpdateOperation.OnlySetChangedFields
		}
	}
	return false
}

// IsARNPrimaryKey returns true if the CRD uses its ARN as its primary key in
// ReadOne calls.
func (r *CRD) IsARNPrimaryKey() bool {
	resGenConfig := r.cfg.GetResourceConfig(r.Names.Original)
	if resGenConfig == nil {
		return false
	}
	return resGenConfig.IsARNPrimaryKey
}

// HasMutuallyExclusiveIdentifiers returns true if the CRD is configured with a
// set of mutually-exclusive identifier fields (see
// mutually_exclusive_identifiers).
func (r *CRD) HasMutuallyExclusiveIdentifiers() bool {
	return len(r.cfg.ResourceMutuallyExclusiveIdentifiers(r.Names.Original)) > 0
}

// GetMutuallyExclusiveIdentifierFields resolves the configured
// mutually_exclusive_identifiers names to their CRD Fields, preserving the
// configured order. It returns an error if a configured name does not match a
// known field.
func (r *CRD) GetMutuallyExclusiveIdentifierFields() ([]*Field, error) {
	identifierNames := r.cfg.ResourceMutuallyExclusiveIdentifiers(r.Names.Original)
	fields := make([]*Field, 0, len(identifierNames))
	for _, identifierName := range identifierNames {
		fPath := names.New(identifierName).Camel
		field, found := r.Fields[fPath]
		if !found {
			return nil, fmt.Errorf(
				"could not find field with path %s for mutually_exclusive_identifiers entry %s",
				fPath, identifierName,
			)
		}
		fields = append(fields, field)
	}
	return fields, nil
}

// IsMutuallyExclusiveIdentifier returns true if the given field is one of the
// resource's configured mutually-exclusive identifier fields.
func (r *CRD) IsMutuallyExclusiveIdentifier(f *Field) bool {
	if f == nil {
		return false
	}
	for _, identifierName := range r.cfg.ResourceMutuallyExclusiveIdentifiers(r.Names.Original) {
		if names.New(identifierName).Camel == f.Names.Camel {
			return true
		}
	}
	return false
}

// GetPrimaryKeyField returns the field designated as the primary key, nil if
// none are specified or an error if multiple are designated.
func (r *CRD) GetPrimaryKeyField() (*Field, error) {
	fConfigs := r.cfg.GetFieldConfigs(r.Names.Original)

	var primaryField *Field
	for fieldName, fieldConfig := range fConfigs {
		if !fieldConfig.IsPrimaryKey {
			continue
		}

		// Multiple primary fields
		if primaryField != nil {
			return nil, fmt.Errorf("multiple fields are marked with is_primary_key")
		}

		fieldNames := names.New(fieldName)
		fPath := fieldNames.Camel
		var found bool
		primaryField, found = r.Fields[fPath]
		if !found {
			return nil, fmt.Errorf("could not find field with path %s for primary key %s", fPath, fieldName)
		}
	}
	return primaryField, nil
}

// GetMatchingInputShapeFieldName returns the name of the field in the Input shape.
// For simplicity, we assume that there will be only one setConfig for the
// any unique sdkField, per operation. Which means that we will never set
// two different sdk field from the same
func (r *CRD) GetMatchingInputShapeFieldName(opType OpType, sdkField string) string {
	// At this stage nil-checks for r.cfg is not necessary
	for _, f := range r.Fields {
		if f.FieldConfig == nil {
			continue
		}
		rmMethod := ResourceManagerMethodFromOpType(opType)
		for _, setCfg := range f.FieldConfig.Set {
			if setCfg == nil || setCfg.IgnoreSDKSetter() {
				continue
			}
			// If the Method attribute is nil, that means the setter config applies to
			// all resource manager methods for this field.
			if setCfg.Method == nil || strings.EqualFold(rmMethod, *setCfg.Method) {
				if setCfg.To != nil && *setCfg.To == sdkField {
					return f.Names.Camel
				}
			}
		}
	}
	return ""
}

// SetOutputCustomMethodName returns custom set output operation as *string for
// given operation on custom resource
func (r *CRD) SetOutputCustomMethodName(
	// The operation to look for the Output shape
	op *awssdkmodel.Operation,
) *string {
	return r.cfg.GetSetOutputCustomMethodName(op)
}

// GetOutputShapeGoType returns the Go type of the supplied operation's Output
// shape, renamed to use the standardized svcsdk alias.
func (r *CRD) GetOutputShapeGoType(
	op *awssdkmodel.Operation,
) (string, error) {
	if op == nil {
		return "", fmt.Errorf("resource %q: called GetOutputShapeGoType on nil operation", r.Names.Original)
	}
	orig := op.OutputRef.GoType()
	// orig will contain "*<OutputShape>" with no package specifier
	return "*svcsdk." + orig[1:], nil
}

// GetOutputWrapperFieldPath returns the JSON-Path of the output wrapper field
// as *string for a given operation.
func (r *CRD) GetOutputWrapperFieldPath(
	op *awssdkmodel.Operation,
) *string {
	return r.cfg.GetOutputWrapperFieldPath(op)
}

// GetInputWrapperFieldPath returns the JSON-Path of the input wrapper field
// as *string for a given operation.
func (r *CRD) GetInputWrapperFieldPath(
	op *awssdkmodel.Operation,
) *string {
	return r.cfg.GetInputWrapperFieldPath(op)
}

// GetOutputShape returns the Output shape for a given operation and applies
// wrapper field path overrides.
func (r *CRD) GetOutputShape(
	op *awssdkmodel.Operation,
) (*awssdkmodel.Shape, error) {
	if op == nil {
		return nil, errors.New("no output shape for nil operation")
	}

	outputShape := op.OutputRef.Shape
	if outputShape == nil {
		return nil, errors.New("output shape not found")
	}

	// Check for wrapper field path overrides
	wrapperFieldPath := r.GetOutputWrapperFieldPath(op)
	if wrapperFieldPath != nil {
		wrapperOutputShape, err := r.getWrapperShape(outputShape,
			*wrapperFieldPath)
		if err != nil {
			return nil, fmt.Errorf(
				"resource %q: unable to unwrap output shape %q with field path override %q: %w",
				r.Names.Original, outputShape.OrigShapeName, *wrapperFieldPath, err,
			)
		}
		outputShape = wrapperOutputShape
	}
	return outputShape, nil
}

// GetInputShape returns the Input shape for a given operation and applies
// wrapper field path overrides. When input_wrapper_field_path is configured,
// this returns the inner wrapper shape instead of the outer input shape.
func (r *CRD) GetInputShape(
	op *awssdkmodel.Operation,
) (*awssdkmodel.Shape, error) {
	if op == nil {
		return nil, errors.New("no input shape for nil operation")
	}

	inputShape := op.InputRef.Shape
	if inputShape == nil {
		return nil, errors.New("input shape not found")
	}

	// Check for wrapper field path overrides
	wrapperFieldPath := r.GetInputWrapperFieldPath(op)
	if wrapperFieldPath != nil {
		wrapperInputShape, err := r.getWrapperShape(inputShape,
			*wrapperFieldPath)
		if err != nil {
			return nil, fmt.Errorf(
				"resource %q: unable to unwrap input shape %q with field path override %q: %w",
				r.Names.Original, inputShape.OrigShapeName, *wrapperFieldPath, err,
			)
		}
		inputShape = wrapperInputShape
	}
	return inputShape, nil
}

// getWrapperShape returns the shape of the last element of a given field path.
// It unwraps the shape and verifies that every element of the field path exists
// in their corresponding parent shape and that they are structures (or lists
// of structures).
func (r *CRD) getWrapperShape(
	shape *awssdkmodel.Shape,
	fieldPath string,
) (*awssdkmodel.Shape, error) {
	if fieldPath == "" {
		return shape, nil
	}
	fp := fieldpath.FromString(fieldPath)
	wrapperField := fp.PopFront()

	memberRef, ok := shape.MemberRefs[wrapperField]
	if !ok {
		return nil, fmt.Errorf(
			"could not find wrapper override field %s in Shape %s",
			wrapperField, shape.ShapeName)
	}

	// wrapper field must be list or structure; otherwise cannot unpack
	if memberRef.Shape.Type == "list" {
		memberRef = &memberRef.Shape.MemberRef
	}
	if memberRef.Shape.Type != "structure" {
		return nil, fmt.Errorf(
			"wrapper overrides can only contain fields of type"+
				" 'structure' or 'list'. Found wrapper override field %s of type '%s'",
			wrapperField, memberRef.Shape.Type)
	}
	return r.getWrapperShape(memberRef.Shape, fp.String())
}

// GetCustomImplementation returns custom implementation method name for the
// supplied operation as specified in generator config
func (r *CRD) GetCustomImplementation(
	// The type of operation
	op *awssdkmodel.Operation,
) string {
	return r.cfg.GetCustomImplementation(op)
}

// UpdateConditionsCustomMethodName returns custom update conditions operation
// as *string for custom resource
func (r *CRD) UpdateConditionsCustomMethodName() string {
	return r.cfg.GetUpdateConditionsCustomMethodName(r.Names.Original)
}

// GetCustomCheckRequiredFieldsMissingMethod returns custom check required fields missing method
// as string for custom resource
func (r *CRD) GetCustomCheckRequiredFieldsMissingMethod(
	// The type of operation
	op *awssdkmodel.Operation,
) string {
	return r.cfg.GetCustomCheckRequiredFieldsMissingMethod(op)
}

// SpecIdentifierField returns the name of the "Name" or string identifier field
// in the Spec.
func (r *CRD) SpecIdentifierField() *string {
	rConfig := r.cfg.GetResourceConfig(r.Names.Original)
	if rConfig != nil {
		for fName, fConfig := range rConfig.Fields {
			if fConfig.IsPrimaryKey {
				return &fName
			}
		}
	}
	lookup := []string{
		"Name",
		r.Names.Original + "Name",
		r.Names.Original + "Id",
	}
	for _, memberName := range r.SpecFieldNames() {
		if util.InStrings(memberName, lookup) {
			return &r.SpecFields[memberName].Names.Camel
		}
	}
	return nil
}

// IsAdoptable returns true if the resource can be adopted
func (r *CRD) IsAdoptable() bool {
	return r.cfg.ResourceIsAdoptable(r.Names.Original)
}

// GetResourcePrintOrderByName returns the Printer Column order-by field name
func (r *CRD) GetResourcePrintOrderByName() string {
	orderBy := r.cfg.GetResourcePrintOrderByName(r.Names.Original)
	if orderBy == "" {
		return "name"
	}
	return orderBy
}

// PrintAgeColumn returns whether the code generator should append 'Age'
// kubebuilder:printcolumn comment marker
func (r *CRD) PrintAgeColumn() bool {
	return r.cfg.ResourceDisplaysAgeColumn(r.Names.Original)
}

// PrintSyncedColumn returns whether the code generator should append 'Sync'
// kubebuilder:printcolumn comment marker
func (r *CRD) PrintSyncedColumn() bool {
	return r.cfg.ResourceDisplaysSyncedColumn(r.Names.Original)
}

func (r *CRD) addAdditionalPrinterColumns(additionalColumns []*ackgenconfig.AdditionalColumnConfig) {
	for _, additionalColumn := range additionalColumns {
		printerColumn := &PrinterColumn{}
		printerColumn.Name = additionalColumn.Name
		printerColumn.JSONPath = additionalColumn.JSONPath
		printerColumn.Type = additionalColumn.Type
		printerColumn.Priority = additionalColumn.Priority
		printerColumn.Index = additionalColumn.Index
		r.additionalPrinterColumns = append(r.additionalPrinterColumns, printerColumn)
	}
}

// checkSpecOrStatus checks whether the new nested field is for Spec or Status struct
// and returns the top level field accordingly
func (crd *CRD) checkSpecOrStatus(
	field string,
) (*Field, bool) {
	fSpec, okSpec := crd.SpecFields[field]
	if okSpec {
		return fSpec, okSpec
	}
	fStatus, okStatus := crd.StatusFields[field]
	if okStatus {
		return fStatus, okStatus
	}
	return nil, false
}

// addCustomNestedFields injects the provided customNestedFields into the
// Spec or Status struct as a nested field. The customNestedFields are
// identified by the field path. The field path is a dot separated string
// that represents the path to the nested field. For example, if we want to
// inject a field called "Password" into the "User" struct, the field path
// would be "User.Password". The field path can be as deep as needed.
func (crd *CRD) addCustomNestedFields(customNestedFields map[string]*ackgenconfig.FieldConfig) error {
	//  We have collected all the nested fields in `customNestedFields` map and now we can process
	//  and validate that they indeed are inject-able (i.e. the parent field is of type struct)
	// and inject them into the Spec or Status struct.
	for customNestedField, customNestedFieldConfig := range customNestedFields {
		fieldParts := strings.Split(customNestedField, ".")
		// we know that the length of fieldParts is at least 2
		// it is safe to access the first element.
		topLevelField := fieldParts[0]

		f, ok := crd.checkSpecOrStatus(topLevelField)
		if !ok {
			return fmt.Errorf(
				"resource %q, custom nested field %q: top-level field %q not found in Spec or Status",
				crd.Names.Original, customNestedField, topLevelField,
			)
		}

		shape := f.ShapeRef.Shape
		isValidShapeType := func(shape *awssdkmodel.Shape) bool {
			if shape.Type == "structure" ||
				(shape.Type == "list" && shape.MemberRef.Shape.Type == "structure") ||
				(shape.Type == "map" && shape.ValueRef.Shape.Type == "structure") {
				return true
			}
			return false
		}

		if !isValidShapeType(shape) {
			return fmt.Errorf(
				"resource %q, custom nested field %q: top-level field %q has type %q, expected structure, []structure or map[]structure",
				crd.Names.Original, customNestedField, topLevelField, shape.Type,
			)
		}

		// We will have to keep track of the previous field in the path
		// to check it's member fields.
		parentField := f

		// loop over the all left fieldParts except the last one
		for _, currentFieldName := range fieldParts[1 : len(fieldParts)-1] {
			currentField, ok := parentField.MemberFields[currentFieldName]
			// if the parentField doesn't contain the current field
			if !ok {
				return fmt.Errorf(
					"resource %q, custom nested field %q: intermediate field %q does not exist",
					crd.Names.Original, customNestedField, currentFieldName,
				)
			}

			shape := currentField.ShapeRef.Shape
			if !isValidShapeType(shape) {
				return fmt.Errorf(
					"resource %q, custom nested field %q: intermediate field %q has type %q, expected structure, []structure or map[]structure",
					crd.Names.Original, customNestedField, currentFieldName, shape.Type,
				)
			}

			parentField = currentField
		}

		// arriving here means that successfully walked the path and
		// parentField is the parent of the new field.

		// the last part is the field name
		fieldName := fieldParts[len(fieldParts)-1]
		typeOverride := customNestedFieldConfig.Type
		shapeRef, err := crd.sdkAPI.GetShapeRefFromType(*typeOverride)
		if err != nil {
			return fmt.Errorf("resource %q, custom nested field %q: %w", crd.Names.Original, customNestedField, err)
		}

		// Create a new field with the provided field name and shapeRef
		newCustomNestedField, err := NewField(crd, fieldName, names.New(fieldName), shapeRef, customNestedFieldConfig)
		if err != nil {
			return fmt.Errorf("resource %q, custom nested field %q: %w", crd.Names.Original, customNestedField, err)
		}

		// Add the new field to the parentField
		parentField.MemberFields[fieldName] = newCustomNestedField
		// Add the new field to the parentField's shapeRef
		memberShapeRef, err := crd.sdkAPI.GetShapeRefFromType(*customNestedFieldConfig.Type)
		if err != nil {
			return fmt.Errorf("resource %q, custom nested field %q: %w", crd.Names.Original, customNestedField, err)
		}
		//parentField.ShapeRef.Shape.MemberRefs[fieldName] = memberShapeRef
		if err := addMemberShapRef(parentField.ShapeRef, memberShapeRef, fieldName); err != nil {
			return fmt.Errorf("resource %q, custom nested field %q: %w", crd.Names.Original, customNestedField, err)
		}
	}
	return nil
}

// addMemberShapRef injects a new member shape into the specified shape.
// It returns an error if the shape type is unsupported or if a member with
// the given field name already exists with a conflicting type.
func addMemberShapRef(shapeRef, memberShapeRef *awssdkmodel.ShapeRef, fieldName string) error {
	var memberRefs map[string]*awssdkmodel.ShapeRef
	switch shapeRef.Shape.Type {
	case "structure":
		memberRefs = shapeRef.Shape.MemberRefs
	case "list":
		memberRefs = shapeRef.Shape.MemberRef.Shape.MemberRefs
	case "map":
		memberRefs = shapeRef.Shape.ValueRef.Shape.MemberRefs
	default:
		return fmt.Errorf("unsupported shape type %q for adding member %q", shapeRef.Shape.Type, fieldName)
	}
	if existing, exists := memberRefs[fieldName]; exists {
		if existing.Shape.Type != memberShapeRef.Shape.Type {
			return fmt.Errorf(
				"member %q already exists in shape %q with type %q, cannot override with type %q",
				fieldName, shapeRef.ShapeName, existing.Shape.Type, memberShapeRef.Shape.Type,
			)
		}
		util.Warnf(
			"member %q already injected into shared shape %q, skipping duplicate\n",
			fieldName, shapeRef.ShapeName,
		)
		return nil
	}
	memberRefs[fieldName] = memberShapeRef
	return nil
}

// ReconcileRequeuOnSuccessSeconds returns the duration after which to requeue
// the custom resource as int
func (r *CRD) ReconcileRequeuOnSuccessSeconds() int {
	return r.cfg.GetReconcileRequeueOnSuccessSeconds(r.Names.Original)
}

// CustomUpdateMethodName returns the name of the custom resourceManager method
// for updating the resource state, if any has been specified in the generator
// config
func (r *CRD) CustomUpdateMethodName() string {
	return r.cfg.GetCustomUpdateMethodName(r.Names.Original)
}

func (r *CRD) CustomFindMethodName() string {
	return r.cfg.GetCustomFindMethodName(r.Names.Original)
}

func (r *CRD) CustomDeleteMethodName() string {
	return r.cfg.GetCustomDeleteMethodName(r.Names.Original)
}

// ListOpMatchFieldNames returns a slice of strings representing the field
// names in the List operation's Output shape's element Shape that we should
// check a corresponding value in the target Spec exists.
func (r *CRD) ListOpMatchFieldNames() []string {
	return r.cfg.GetListOpMatchFieldNames(r.Names.Original)
}

// GetAllRenames returns all the field renames observed in the generator config
// for a given OpType.
func (r *CRD) GetAllRenames(op OpType) map[string]string {
	opMap, err := r.sdkAPI.GetOperationMap(r.cfg)
	if err != nil {
		panic(err)
	}
	operations := (*opMap)[op]
	return r.cfg.GetAllRenames(r.Names.Original, operations)
}

// GetIdentifiers returns the identifier fields of a given CRD which
// can be singular or plural. Note, these fields will be the *original* field
// names from the API model shape, not renamed field names.
func (r *CRD) GetIdentifiers() []string {
	var identifiers []string
	if r == nil {
		return identifiers
	}
	identifierLookup := []string{
		"Id",
		"ID",
		"Ids",
		"IDs",
		r.Names.Original + "Id",
		r.Names.Original + "ID",
		r.Names.Original + "Ids",
		r.Names.Original + "IDs",
		"Name",
		"Names",
		r.Names.Original + "Name",
		r.Names.Original + "Names",
	}

	for _, id := range identifierLookup {
		_, found := r.SpecFields[id]
		if !found {
			_, found = r.StatusFields[id]
		}
		if found {
			identifiers = append(identifiers, id)
		}
	}

	return identifiers
}

// GetSanitizedMemberPath takes a shape member field, checks for renames, checks
// for existence in Spec and Status, then constructs and returns the var path.
// Returns error if memberName is not present in either Spec or Status.
func (r *CRD) GetSanitizedMemberPath(
	memberName string,
	op *awssdkmodel.Operation,
	koVarName string) (string, error) {
	resVarPath := koVarName
	cfg := r.Config()

	// Handles field renames, if applicable
	fieldName := cfg.GetResourceFieldName(
		r.Names.Original,
		op.ExportedName,
		memberName,
	)
	cleanFieldNames := names.New(fieldName)
	pathFieldName := cleanFieldNames.Camel

	inSpec, inStatus := r.HasMember(fieldName, op.ExportedName)
	if inSpec {
		resVarPath = resVarPath + cfg.PrefixConfig.SpecField + "." + pathFieldName
	} else if inStatus {
		resVarPath = resVarPath + cfg.PrefixConfig.StatusField + "." + pathFieldName
	} else {
		return "", fmt.Errorf(
			"the required field %s is NOT present in CR's Spec or Status", memberName)
	}
	return resVarPath, nil
}

// HasMember returns true in the respective field if Spec xor Status field
// contains memberName or rename
func (r *CRD) HasMember(
	memberName string,
	operationName string,
) (inSpec bool, inStatus bool) {
	fieldName := r.Config().GetResourceFieldName(
		r.Names.Original,
		operationName,
		memberName,
	)
	if _, found := r.SpecFields[fieldName]; found {
		inSpec = true
	} else if _, found := r.StatusFields[fieldName]; found {
		inStatus = true
	}
	return inSpec, inStatus
}

// HasReferenceFields returns true if any of the fields in CRD is a reference
// field. Otherwise returns false
func (r *CRD) HasReferenceFields() bool {
	for _, field := range r.Fields {
		if field.HasReference() {
			return true
		}
	}
	return false
}

// HasSecretFields returns true if any field in this CRD is marked as a
// SecretKeyReference.
func (r *CRD) HasSecretFields() bool {
	for _, field := range r.Fields {
		if field.FieldConfig != nil && field.FieldConfig.IsSecret {
			return true
		}
	}
	return false
}

// SecretFieldPaths returns the field paths of all fields in this CRD that are
// marked as SecretKeyReference.
func (r *CRD) SecretFieldPaths() []string {
	var paths []string
	for path, field := range r.Fields {
		if field.FieldConfig != nil && field.FieldConfig.IsSecret {
			paths = append(paths, path)
		}
	}
	return paths
}

// ReferencedServiceNames returns the set of service names for ACK controllers
// whose resources are referenced inside the CRD. The service name is
// the go package name for the AWS service inside aws-sdk-go.
//
// If a CRD has no reference fields, nil is returned(zero vale of slice)
func (r *CRD) ReferencedServiceNames() (serviceNames []string) {
	// We are using Map to implement a Set of service names
	serviceNamesMap := make(map[string]struct{})
	existsValue := struct{}{}

	for _, field := range r.Fields {
		if serviceName := field.ReferencedServiceName(); serviceName != "" {
			serviceNamesMap[serviceName] = existsValue
		}
	}

	for serviceName := range serviceNamesMap {
		serviceNames = append(serviceNames, serviceName)
	}
	sort.Strings(serviceNames)
	return serviceNames
}

// SortedFieldNames returns the fieldNames of the CRD in a sorted
// order.
func (r *CRD) SortedFieldNames() []string {
	fieldNames := make([]string, 0, len(r.Fields))
	for fieldName := range r.Fields {
		fieldNames = append(fieldNames, fieldName)
	}
	sort.Strings(fieldNames)
	return fieldNames
}

// NewCRD returns a pointer to a new `ackmodel.CRD` struct that describes a
// single top-level resource in an AWS service API
func NewCRD(
	sdkAPI *SDKAPI,
	cfg *ackgenconfig.Config,
	docCfg *ackgenconfig.DocumentationConfig,
	crdNames names.Names,
	ops Ops,
) *CRD {
	pluralize := pluralize.NewClient()
	kind := crdNames.Camel
	plural := pluralize.Plural(kind)
	return &CRD{
		sdkAPI:                   sdkAPI,
		cfg:                      cfg,
		docCfg:                   docCfg,
		Names:                    crdNames,
		Kind:                     kind,
		Plural:                   plural,
		Ops:                      ops,
		additionalPrinterColumns: make([]*PrinterColumn, 0),
		SpecFields:               map[string]*Field{},
		StatusFields:             map[string]*Field{},
		Fields:                   map[string]*Field{},
		ShortNames:               cfg.GetResourceShortNames(kind),
	}
}

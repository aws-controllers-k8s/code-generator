{{/*
"read_referenced_resource_and_validate" template should be invoked with a field as
parameter
Ex: {{ template "read_referenced_resource_and_validate" $field }}
Where field is of type 'Field' from aws-controllers-k8s/code-generator/pkg/model
 */}}
{{- define "read_referenced_resource_and_validate" -}}
{{- $objType := ( printf "%sapitypes.%s" .ReferencedServiceName .FieldConfig.References.Resource ) -}}
{{- if eq .FieldConfig.References.ServiceName "" -}}
{{- $objType = ( printf "svcapitypes.%s" .FieldConfig.References.Resource) -}}
{{ end -}}
// getReferencedResourceState_{{ .FieldConfig.References.Resource }} returns nil when the referenced resource's value
// can be used: always while the referencing resource is being deleted, as it
// only needs the identifier, else once it is synced and not Terminal or deleting.
func getReferencedResourceState_{{ .FieldConfig.References.Resource }}(
	ctx context.Context,
	apiReader client.Reader,
	obj *{{ $objType }},
	name string, // the Kubernetes name of the referenced resource
	namespace string, // the Kubernetes namespace of the referenced resource
	deleting bool, // whether the referencing resource is being deleted
) error {
	namespacedName := types.NamespacedName{
		Namespace: namespace,
		Name: name,
	}
	err := apiReader.Get(ctx, namespacedName, obj)
	if err != nil {
		return err
	}
{{if not .FieldConfig.References.SkipResourceStateValidations -}}
	if !deleting {
		for _, cond := range obj.Status.Conditions {
			if cond.Type == ackv1alpha1.ConditionTypeTerminal &&
				cond.Status == corev1.ConditionTrue {
				return ackerr.ResourceReferenceTerminalFor(
					"{{ .FieldConfig.References.Resource }}",
					namespace, name)
			}
		}
		if obj.GetDeletionTimestamp() != nil {
			return fmt.Errorf("%w: it is being deleted",
				ackerr.ResourceReferenceNotSyncedFor(
					"{{ .FieldConfig.References.Resource }}",
					namespace, name))
		}
		var refResourceSynced bool
		for _, cond := range obj.Status.Conditions {
			if cond.Type == ackv1alpha1.ConditionTypeResourceSynced &&
				cond.Status == corev1.ConditionTrue {
				refResourceSynced = true
			}
		}
		if !refResourceSynced {
			return ackerr.ResourceReferenceNotSyncedFor(
				"{{ .FieldConfig.References.Resource }}",
				namespace, name)
		}
	}
	if {{ CheckNilReferencesPath . "obj" }} {
		return ackerr.ResourceReferenceMissingTargetFieldFor(
			"{{ .FieldConfig.References.Resource }}",
			namespace, name,
			"{{ .FieldConfig.References.Path }}")
	}
{{- else -}}
	for _, cond := range obj.Status.Conditions {
		if cond.Type == ackv1alpha1.ConditionTypeTerminal &&
			cond.Status == corev1.ConditionTrue && !deleting {
			return ackerr.ResourceReferenceTerminalFor(
				"{{ .FieldConfig.References.Resource }}",
				namespace, name)
		}
	}
{{- end}}
	return nil
}
{{- end -}}

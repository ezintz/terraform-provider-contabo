package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dataschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type checkCollectionModel struct {
	ID                        types.Int64  `tfsdk:"id"`
	ObjectType                types.String `tfsdk:"object_type"`
	ObjectID                  types.String `tfsdk:"object_id"`
	CheckCollectionTemplateID types.Int64  `tfsdk:"check_collection_template_id"`
	Status                    types.String `tfsdk:"status"`
	Internal                  types.Bool   `tfsdk:"internal"`
	CheckTemplates            types.List   `tfsdk:"check_templates"`
	Checks                    types.List   `tfsdk:"checks"`
	CreatedDate               types.String `tfsdk:"created_date"`
	ModifiedDate              types.String `tfsdk:"modified_date"`
	TenantID                  types.String `tfsdk:"tenant_id"`
	CustomerID                types.String `tfsdk:"customer_id"`
}

type checkCollectionStepModel struct {
	CheckID               types.Int64 `tfsdk:"check_id"`
	CheckTemplateID       types.Int64 `tfsdk:"check_template_id"`
	ParentCheckTemplateID types.Int64 `tfsdk:"parent_check_template_id"`
	RunConcurrent         types.Bool  `tfsdk:"run_concurrent"`
	IgnoreErrors          types.Bool  `tfsdk:"ignore_errors"`
}

type exactCheckCollection struct {
	contabo.ExtCheckCollectionResponse
	CheckCollectionID runNumber                  `json:"checkCollectionId"`
	CheckTemplates    []exactCheckCollectionStep `json:"checkTemplates"`
	Checks            []exactCheck               `json:"checks"`
}

type exactCheckCollectionStep struct {
	contabo.CheckCollectionCheckTemplates
	CheckID        runNumber                  `json:"checkId"`
	CheckTemplates []exactCheckCollectionStep `json:"checkTemplates"`
}

// flatCheckSteps lays the tree of check templates out as a list, because a schema
// cannot nest without an end. Every step comes right after the one it is
// below.
func flatCheckSteps(steps []exactCheckCollectionStep, parent types.Int64) []checkCollectionStepModel {
	flat := []checkCollectionStepModel{}
	for _, step := range steps {
		id := types.Int64Value(int64(step.CheckTemplateId))
		flat = append(flat, checkCollectionStepModel{
			CheckID: step.CheckID.orNull(), CheckTemplateID: id, ParentCheckTemplateID: parent,
			RunConcurrent: types.BoolValue(step.RunConcurrent), IgnoreErrors: types.BoolValue(step.IgnoreErrors),
		})
		flat = append(flat, flatCheckSteps(step.CheckTemplates, id)...)
	}
	return flat
}

func checkCollectionFromAPI(collection exactCheckCollection, diags *diag.Diagnostics) checkCollectionModel {
	return checkCollectionModel{
		ID:                        collection.CheckCollectionID.value(),
		ObjectType:                types.StringValue(string(collection.ObjectType)),
		ObjectID:                  types.StringValue(collection.ObjectId),
		CheckCollectionTemplateID: types.Int64Value(int64(collection.CheckCollectionTemplateId)),
		Status:                    types.StringValue(string(collection.Status)),
		Internal:                  types.BoolValue(collection.Internal),
		CheckTemplates:            runListOf(checkCollectionStepAttributes(), flatCheckSteps(collection.CheckTemplates, types.Int64Null()), diags),
		Checks:                    runListOf(checkAttributes(false), checksFromAPI(collection.Checks, diags), diags),
		CreatedDate:               runTime(collection.CreatedDate),
		ModifiedDate:              runTime(collection.ModifiedDate),
		TenantID:                  types.StringValue(collection.TenantId),
		CustomerID:                types.StringValue(collection.CustomerId),
	}
}

func readCheckCollection(ctx context.Context, client *contabo.ClientWithResponses, id types.Int64, without types.Set) (exactCheckCollection, error) {
	return oneRun[exactCheckCollection](body(client.GetExtCheckCollectionWithResponse(ctx, 0, &contabo.GetExtCheckCollectionParams{
		ExcludeCheckStatuses: excludedCheckStatuses[contabo.GetExtCheckCollectionParamsExcludeCheckStatuses](without),
	}, runPath(id))))
}

func excludedCheckStatuses[T ~string](statuses types.Set) *[]T {
	if len(statuses.Elements()) == 0 {
		return nil
	}
	var excluded []T
	for _, status := range statuses.Elements() {
		if text, ok := status.(types.String); ok {
			excluded = append(excluded, T(text.ValueString()))
		}
	}
	return &excluded
}

func excludeStatusesAttribute() dataschema.SetAttribute {
	return dataschema.SetAttribute{
		Optional: true, ElementType: types.StringType,
		MarkdownDescription: "Leaves checks with these statuses out of `checks`, for example `[\"successful\", \"skipped\"]` " +
			"to see only what needs attention.",
		Validators: []validator.Set{setvalidator.ValueStringsAre(stringvalidator.OneOf(runStatuses...))},
	}
}

const (
	checkStepsDoc    = " The templates are listed in order, each followed by those nested below it."
	parentStepDoc    = "Number of the check template this one is nested below. Null at the top."
	runConcurrentDoc = "Whether the check may run at the same time as others."
	ignoreErrorsDoc  = "Whether the collection carries on when this check fails."
)

func checkCollectionStepAttributes() map[string]dataschema.Attribute {
	return map[string]dataschema.Attribute{
		"check_id":                 dataschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the check that was started from the template."},
		"check_template_id":        dataschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the check template."},
		"parent_check_template_id": dataschema.Int64Attribute{Computed: true, MarkdownDescription: parentStepDoc},
		"run_concurrent":           dataschema.BoolAttribute{Computed: true, MarkdownDescription: runConcurrentDoc},
		"ignore_errors":            dataschema.BoolAttribute{Computed: true, MarkdownDescription: ignoreErrorsDoc},
	}
}

func checkCollectionAttributes(idGiven bool) map[string]dataschema.Attribute {
	attributes := runAttributes("check collection", idGiven)
	attributes["check_collection_template_id"] = dataschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the template, which says what checks the collection consists of."}
	attributes["check_templates"] = runNestedList("How the collection is put together."+checkStepsDoc, checkCollectionStepAttributes())
	attributes["checks"] = runNestedList("The checks with their results.", checkAttributes(false))
	return attributes
}

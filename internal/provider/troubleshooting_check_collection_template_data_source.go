package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type checkCollectionTemplateModel struct {
	ID             types.Int64                        `tfsdk:"id"`
	Name           types.String                       `tfsdk:"name"`
	Description    types.String                       `tfsdk:"description"`
	Internal       types.Bool                         `tfsdk:"internal"`
	ObjectType     types.String                       `tfsdk:"object_type"`
	CheckTemplates []checkCollectionTemplateStepModel `tfsdk:"check_templates"`
	CreatedDate    types.String                       `tfsdk:"created_date"`
	ModifiedDate   types.String                       `tfsdk:"modified_date"`
	TenantID       types.String                       `tfsdk:"tenant_id"`
	CustomerID     types.String                       `tfsdk:"customer_id"`
}

type checkCollectionTemplateStepModel struct {
	CheckTemplateID       types.Int64           `tfsdk:"check_template_id"`
	ParentCheckTemplateID types.Int64           `tfsdk:"parent_check_template_id"`
	RunConcurrent         types.Bool            `tfsdk:"run_concurrent"`
	IgnoreErrors          types.Bool            `tfsdk:"ignore_errors"`
	RemedyTemplates       []remedyTemplateModel `tfsdk:"remedy_templates"`
}

func checkCollectionTemplateFromAPI(template contabo.ExtCheckCollectionTemplateResponse) checkCollectionTemplateModel {
	return checkCollectionTemplateModel{
		ID:             types.Int64Value(int64(template.CheckCollectionTemplateId)),
		Name:           types.StringValue(template.Name),
		Description:    types.StringValue(template.Description),
		Internal:       types.BoolValue(template.Internal),
		ObjectType:     types.StringValue(string(template.ObjectType)),
		CheckTemplates: flatTemplateSteps(template.CheckTemplates, types.Int64Null()),
		CreatedDate:    runTime(template.CreatedDate),
		ModifiedDate:   runTime(template.ModifiedDate),
		TenantID:       types.StringValue(template.TenantId),
		CustomerID:     types.StringValue(template.CustomerId),
	}
}

func flatTemplateSteps(steps []contabo.CheckCollectionTemplatesCheckTemplates, parent types.Int64) []checkCollectionTemplateStepModel {
	flat := []checkCollectionTemplateStepModel{}
	for _, step := range steps {
		id := types.Int64Value(int64(step.CheckTemplateId))
		var remedies []contabo.RemedyTemplateSummary
		if step.RemedyTemplates != nil {
			remedies = *step.RemedyTemplates
		}
		flat = append(flat, checkCollectionTemplateStepModel{
			CheckTemplateID: id, ParentCheckTemplateID: parent,
			RunConcurrent: types.BoolValue(step.RunConcurrent), IgnoreErrors: types.BoolValue(step.IgnoreErrors),
			RemedyTemplates: remedyTemplatesFromAPI(remedies),
		})
		if step.CheckTemplates != nil {
			flat = append(flat, flatTemplateSteps(*step.CheckTemplates, id)...)
		}
	}
	return flat
}

func checkCollectionTemplateAttributes(idGiven bool) map[string]schema.Attribute {
	id := schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the template, for `check_collection_template_id` of a `contabo_check_collection`."}
	if idGiven {
		id = schema.Int64Attribute{
			Required: true, MarkdownDescription: id.MarkdownDescription,
			Validators: []validator.Int64{int64validator.AtLeast(1)},
		}
	}
	return map[string]schema.Attribute{
		"id":          id,
		"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the template, for example `Instance checks`."},
		"description": schema.StringAttribute{Computed: true, MarkdownDescription: "What the checks look at."},
		"internal":    schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether Contabo hides the template in the customer panel."},
		"object_type": schema.StringAttribute{Computed: true, MarkdownDescription: "What kind of object the checks are for. Contabo knows only `vserver`, a server."},
		"check_templates": runNestedList("The checks the collection consists of."+checkStepsDoc, map[string]schema.Attribute{
			"check_template_id":        schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the check template, for `check_template_id` of a `contabo_check`."},
			"parent_check_template_id": schema.Int64Attribute{Computed: true, MarkdownDescription: parentStepDoc},
			"run_concurrent":           schema.BoolAttribute{Computed: true, MarkdownDescription: runConcurrentDoc},
			"ignore_errors":            schema.BoolAttribute{Computed: true, MarkdownDescription: ignoreErrorsDoc},
			"remedy_templates":         runNestedList("Remedies Contabo offers for what the check looks at.", remedyTemplateAttributes()),
		}),
		"created_date":  schema.StringAttribute{Computed: true, MarkdownDescription: "When Contabo created the template."},
		"modified_date": schema.StringAttribute{Computed: true, MarkdownDescription: "When Contabo last changed the template."},
		"tenant_id":     schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch, for example `DE`."},
		"customer_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number Contabo gives for the template."},
	}
}

type checkCollectionTemplateDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*checkCollectionTemplateDataSource)(nil)

func newCheckCollectionTemplateDataSource() datasource.DataSource {
	return &checkCollectionTemplateDataSource{}
}

func (d *checkCollectionTemplateDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_check_collection_template"
}

func (d *checkCollectionTemplateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One of the sets of troubleshooting checks Contabo offers, found by its number. To find one by name, " +
			"use `contabo_check_collection_templates`.",
		Attributes: checkCollectionTemplateAttributes(true),
	}
}

func (d *checkCollectionTemplateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config checkCollectionTemplateModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := d.client.GetExtCheckCollectionTemplateWithResponse(ctx, float64(config.ID.ValueInt64()), &contabo.GetExtCheckCollectionTemplateParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the check collection template", err)
		return
	}
	template, err := one(reply.JSON200, func(e *contabo.ExtCheckCollectionTemplatesGetResponse) []contabo.ExtCheckCollectionTemplateResponse {
		return e.Data
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the check collection template", err)
		return
	}
	state := checkCollectionTemplateFromAPI(template)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type checkCollectionTemplatesDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*checkCollectionTemplatesDataSource)(nil)

func newCheckCollectionTemplatesDataSource() datasource.DataSource {
	return &checkCollectionTemplatesDataSource{}
}

type checkCollectionTemplatesModel struct {
	ObjectType               types.String                   `tfsdk:"object_type"`
	CreationStartTime        types.String                   `tfsdk:"creation_start_time"`
	CreationEndTime          types.String                   `tfsdk:"creation_end_time"`
	ModificationStartTime    types.String                   `tfsdk:"modification_start_time"`
	ModificationEndTime      types.String                   `tfsdk:"modification_end_time"`
	CheckCollectionTemplates []checkCollectionTemplateModel `tfsdk:"check_collection_templates"`
}

func (d *checkCollectionTemplatesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_check_collection_templates"
}

func (d *checkCollectionTemplatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := runFilterAttributes("templates")
	delete(attributes, "object_id")
	// The description lists no allowed values for this one filter, so none are
	// enforced.
	attributes["object_type"] = schema.StringAttribute{
		Optional: true, Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
		MarkdownDescription: "Only templates for this kind of object, for example `vserver`, a server.",
	}
	attributes["check_collection_templates"] = runNestedList("The templates found, in the order Contabo returns them.", checkCollectionTemplateAttributes(false))
	resp.Schema = schema.Schema{
		MarkdownDescription: "The sets of troubleshooting checks Contabo offers, for use in a `contabo_check_collection`. It is also " +
			"the way to find the numbers of single checks and of remedies, which Contabo does not list anywhere else.",
		Attributes: attributes,
	}
}

func (d *checkCollectionTemplatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state checkCollectionTemplatesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	templates, err := contabo.All(func(page, size *int64) ([]contabo.ExtCheckCollectionTemplateResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.ListExtCheckCollectionTemplatesWithResponse(ctx,
			&contabo.ListExtCheckCollectionTemplatesParams{
				Page: page, Size: size,
				ObjectType:            state.ObjectType.ValueStringPointer(),
				CreationStartTime:     runMoment(state.CreationStartTime),
				CreationEndTime:       runMoment(state.CreationEndTime),
				ModificationStartTime: runMoment(state.ModificationStartTime),
				ModificationEndTime:   runMoment(state.ModificationEndTime),
			})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the check collection templates", err)
		return
	}
	state.CheckCollectionTemplates = make([]checkCollectionTemplateModel, 0, len(templates))
	for _, template := range templates {
		state.CheckCollectionTemplates = append(state.CheckCollectionTemplates, checkCollectionTemplateFromAPI(template))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

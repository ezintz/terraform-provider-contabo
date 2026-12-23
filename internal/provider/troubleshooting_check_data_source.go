package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type checkDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*checkDataSource)(nil)

func newCheckDataSource() datasource.DataSource { return &checkDataSource{} }

func (d *checkDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_check"
}

func (d *checkDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One troubleshooting check that was started before, found by its number. It is read as it is, " +
			"finished or not. To start one, use the resource `contabo_check`.",
		Attributes: checkAttributes(true),
	}
}

func (d *checkDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config checkModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check, err := readCheck(ctx, d.client, config.ID)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the check", err)
		return
	}
	state := checkFromAPI(check, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type checksDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*checksDataSource)(nil)

func newChecksDataSource() datasource.DataSource { return &checksDataSource{} }

type checksModel struct {
	runFilters
	Status            types.String `tfsdk:"status"`
	CheckCollectionID types.Int64  `tfsdk:"check_collection_id"`
	CheckTemplateID   types.Int64  `tfsdk:"check_template_id"`
	Checks            []checkModel `tfsdk:"checks"`
}

func (d *checksDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_checks"
}

func (d *checksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := runFilterAttributes("checks")
	attributes["status"] = runStatusFilter("checks")
	attributes["check_collection_id"] = schema.Int64Attribute{Optional: true, MarkdownDescription: "Only checks that belong to the check collection with this number."}
	attributes["check_template_id"] = runTemplateIDFilter("Only checks made from the check template with this number.")
	attributes["checks"] = runNestedList("The checks found, in the order Contabo returns them.", checkAttributes(false))
	resp.Schema = schema.Schema{
		MarkdownDescription: "The troubleshooting checks that were run on the account's servers. Several filters narrow the result together.",
		Attributes:          attributes,
	}
}

func (d *checksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state checksModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	checks, err := contabo.All(func(page, size *int64) ([]contabo.ExtCheckResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.ListExtChecksWithResponse(ctx, &contabo.ListExtChecksParams{
			Page: page, Size: size,
			ObjectType:            runEnumFilter[contabo.ListExtChecksParamsObjectType](state.ObjectType),
			ObjectId:              state.ObjectID.ValueStringPointer(),
			Status:                runEnumFilter[contabo.ListExtChecksParamsStatus](state.Status),
			CheckCollectionId:     runIDPointer(state.CheckCollectionID),
			CheckTemplateId:       runIDPointer(state.CheckTemplateID),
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
		apiFailure(&resp.Diagnostics, "list the checks", err)
		return
	}
	state.Checks = checksFromAPI(checks, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

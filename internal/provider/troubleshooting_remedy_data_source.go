package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type remedyDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*remedyDataSource)(nil)

func newRemedyDataSource() datasource.DataSource { return &remedyDataSource{} }

func (d *remedyDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_remedy"
}

func (d *remedyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One remedy that was started before, found by its number. It is read as it is, finished or not, and " +
			"nothing is done to the server. To start one, use the resource `contabo_remedy`.",
		Attributes: remedyAttributes(true),
	}
}

func (d *remedyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config remedyModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	remedy, err := readRemedy(ctx, d.client, config.ID)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the remedy", err)
		return
	}
	state := remedyFromAPI(remedy)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type remediesDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*remediesDataSource)(nil)

func newRemediesDataSource() datasource.DataSource { return &remediesDataSource{} }

type remediesModel struct {
	runFilters
	Status             types.String  `tfsdk:"status"`
	RemedyCollectionID types.Int64   `tfsdk:"remedy_collection_id"`
	RemedyTemplateID   types.Int64   `tfsdk:"remedy_template_id"`
	Remedies           []remedyModel `tfsdk:"remedies"`
}

func (d *remediesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_remedies"
}

func (d *remediesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := runFilterAttributes("remedies")
	attributes["status"] = runStatusFilter("remedies")
	attributes["remedy_collection_id"] = schema.Int64Attribute{Optional: true, MarkdownDescription: "Only remedies that belong to the remedy collection with this number."}
	attributes["remedy_template_id"] = runTemplateIDFilter("Only remedies made from the remedy template with this number.")
	attributes["remedies"] = runNestedList("The remedies found, in the order Contabo returns them.", remedyAttributes(false))
	resp.Schema = schema.Schema{
		MarkdownDescription: "The remedies that were run on the account's servers. Several filters narrow the result together.",
		Attributes:          attributes,
	}
}

func (d *remediesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state remediesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	remedies, err := contabo.All(func(page, size *int64) ([]contabo.ExtRemedyResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.ListExtRemediesWithResponse(ctx, &contabo.ListExtRemediesParams{
			Page: page, Size: size,
			ObjectType:            runEnumFilter[contabo.ListExtRemediesParamsObjectType](state.ObjectType),
			ObjectId:              state.ObjectID.ValueStringPointer(),
			Status:                runEnumFilter[contabo.ListExtRemediesParamsStatus](state.Status),
			RemedyCollectionId:    runIDPointer(state.RemedyCollectionID),
			RemedyTemplateId:      runIDPointer(state.RemedyTemplateID),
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
		apiFailure(&resp.Diagnostics, "list the remedies", err)
		return
	}
	state.Remedies = make([]remedyModel, 0, len(remedies))
	for _, remedy := range remedies {
		state.Remedies = append(state.Remedies, remedyFromAPI(remedy))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

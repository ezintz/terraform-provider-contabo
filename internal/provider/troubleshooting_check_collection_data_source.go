package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type checkCollectionDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*checkCollectionDataSource)(nil)

func newCheckCollectionDataSource() datasource.DataSource { return &checkCollectionDataSource{} }

type checkCollectionDataModel struct {
	checkCollectionModel
	ExcludeCheckStatuses types.Set `tfsdk:"exclude_check_statuses"`
}

func (d *checkCollectionDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_check_collection"
}

func (d *checkCollectionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := checkCollectionAttributes(true)
	attributes["exclude_check_statuses"] = excludeStatusesAttribute()
	resp.Schema = schema.Schema{
		MarkdownDescription: "One set of troubleshooting checks that was started before, found by its number. It is read as " +
			"it is, finished or not. To start one, use the resource `contabo_check_collection`.",
		Attributes: attributes,
	}
}

func (d *checkCollectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state checkCollectionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	collection, err := readCheckCollection(ctx, d.client, state.ID, state.ExcludeCheckStatuses)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the check collection", err)
		return
	}
	state.checkCollectionModel = checkCollectionFromAPI(collection, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type checkCollectionsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*checkCollectionsDataSource)(nil)

func newCheckCollectionsDataSource() datasource.DataSource { return &checkCollectionsDataSource{} }

type checkCollectionsModel struct {
	runFilters
	CheckCollectionTemplateID types.Int64            `tfsdk:"check_collection_template_id"`
	ExcludeCheckStatuses      types.Set              `tfsdk:"exclude_check_statuses"`
	CheckCollections          []checkCollectionModel `tfsdk:"check_collections"`
}

func (d *checkCollectionsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_check_collections"
}

func (d *checkCollectionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := runFilterAttributes("check collections")
	attributes["check_collection_template_id"] = runTemplateIDFilter("Only check collections made from the template with this number.")
	attributes["exclude_check_statuses"] = excludeStatusesAttribute()
	attributes["check_collections"] = runNestedList("The check collections found, in the order Contabo returns them.", checkCollectionAttributes(false))
	resp.Schema = schema.Schema{
		MarkdownDescription: "The sets of troubleshooting checks that were run on the account's servers, with their results. " +
			"Several filters narrow the result together.",
		Attributes: attributes,
	}
}

func (d *checkCollectionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state checkCollectionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	collections, err := contabo.All(func(page, size *int64) ([]contabo.ExtCheckCollectionResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.ListExtCheckCollectionsWithResponse(ctx, &contabo.ListExtCheckCollectionsParams{
			Page: page, Size: size,
			ObjectType:                runEnumFilter[contabo.ListExtCheckCollectionsParamsObjectType](state.ObjectType),
			ObjectId:                  state.ObjectID.ValueStringPointer(),
			CheckCollectionTemplateId: runIDPointer(state.CheckCollectionTemplateID),
			ExcludeCheckStatuses:      excludedCheckStatuses[contabo.ListExtCheckCollectionsParamsExcludeCheckStatuses](state.ExcludeCheckStatuses),
			CreationStartTime:         runMoment(state.CreationStartTime),
			CreationEndTime:           runMoment(state.CreationEndTime),
			ModificationStartTime:     runMoment(state.ModificationStartTime),
			ModificationEndTime:       runMoment(state.ModificationEndTime),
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
		apiFailure(&resp.Diagnostics, "list the check collections", err)
		return
	}
	state.CheckCollections = make([]checkCollectionModel, 0, len(collections))
	for _, collection := range collections {
		state.CheckCollections = append(state.CheckCollections, checkCollectionFromAPI(collection, &resp.Diagnostics))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type objectStorageStatsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*objectStorageStatsDataSource)(nil)

func newObjectStorageStatsDataSource() datasource.DataSource { return &objectStorageStatsDataSource{} }

type objectStorageStatsModel struct {
	ObjectStorageID     types.String  `tfsdk:"object_storage_id"`
	UsedSpaceTB         types.Float64 `tfsdk:"used_space_tb"`
	UsedSpacePercentage types.Float64 `tfsdk:"used_space_percentage"`
	NumberOfObjects     types.Int64   `tfsdk:"number_of_objects"`
	TenantID            types.String  `tfsdk:"tenant_id"`
	CustomerID          types.String  `tfsdk:"customer_id"`
}

func (d *objectStorageStatsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_object_storage_stats"
}

func (d *objectStorageStatsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "How full an object storage is. Contabo updates these numbers from time to time; they are not live.",
		Attributes: map[string]schema.Attribute{
			"object_storage_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the object storage.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"used_space_tb":         schema.Float64Attribute{Computed: true, MarkdownDescription: "Space used, in TB."},
			"used_space_percentage": schema.Float64Attribute{Computed: true, MarkdownDescription: "Space used, in percent of the space bought, from 0 to 100."},
			"number_of_objects":     schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of files and folders in the storage."},
			"tenant_id":             schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
			"customer_id":           schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
		},
	}
}

func (d *objectStorageStatsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state objectStorageStatsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := d.client.RetrieveObjectStoragesStatsWithResponse(ctx, state.ObjectStorageID.ValueString(), &contabo.RetrieveObjectStoragesStatsParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "read how full the object storage is", err)
		return
	}
	stats, err := one(reply.JSON200, func(e *contabo.ObjectStoragesStatsResponse) []contabo.ObjectStoragesStatsResponseData { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "read how full the object storage is", err)
		return
	}
	state.UsedSpaceTB = types.Float64Value(stats.UsedSpaceTB)
	state.UsedSpacePercentage = types.Float64Value(stats.UsedSpacePercentage)
	state.NumberOfObjects = types.Int64Value(stats.NumberOfObjects)
	state.TenantID = types.StringValue(stats.TenantId)
	state.CustomerID = types.StringValue(stats.CustomerId)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

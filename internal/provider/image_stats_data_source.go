package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type imageStatsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*imageStatsDataSource)(nil)

func newImageStatsDataSource() datasource.DataSource { return &imageStatsDataSource{} }

type imageStatsModel struct {
	CurrentImagesCount types.Int64   `tfsdk:"current_images_count"`
	TotalSizeMB        types.Float64 `tfsdk:"total_size_mb"`
	UsedSizeMB         types.Float64 `tfsdk:"used_size_mb"`
	FreeSizeMB         types.Float64 `tfsdk:"free_size_mb"`
	TenantID           types.String  `tfsdk:"tenant_id"`
	CustomerID         types.String  `tfsdk:"customer_id"`
}

func (d *imageStatsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_image_stats"
}

func (d *imageStatsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "How much of the storage for custom images is used. Contabo refuses a new custom image that does not fit.",
		Attributes: map[string]schema.Attribute{
			"current_images_count": schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of custom images in the account."},
			"total_size_mb":        schema.Float64Attribute{Computed: true, MarkdownDescription: "Storage available for custom images in total, in MB."},
			"used_size_mb":         schema.Float64Attribute{Computed: true, MarkdownDescription: "Storage taken up by custom images, in MB."},
			"free_size_mb":         schema.Float64Attribute{Computed: true, MarkdownDescription: "Storage left for custom images, in MB."},
			"tenant_id":            schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
			"customer_id":          schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
		},
	}
}

func (d *imageStatsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	reply, err := d.client.RetrieveCustomImagesStatsWithResponse(ctx, &contabo.RetrieveCustomImagesStatsParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "read how much image storage is used", err)
		return
	}
	stats, err := one(reply.JSON200, func(e *contabo.CustomImagesStatsResponse) []contabo.CustomImagesStatsResponseData { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "read how much image storage is used", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &imageStatsModel{
		CurrentImagesCount: types.Int64Value(int64(stats.CurrentImagesCount)),
		TotalSizeMB:        types.Float64Value(stats.TotalSizeMb),
		UsedSizeMB:         types.Float64Value(stats.UsedSizeMb),
		FreeSizeMB:         types.Float64Value(stats.FreeSizeMb),
		TenantID:           types.StringValue(stats.TenantId),
		CustomerID:         types.StringValue(stats.CustomerId),
	})...)
}

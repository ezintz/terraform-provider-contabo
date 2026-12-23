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

type dataCentersDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*dataCentersDataSource)(nil)

func newDataCentersDataSource() datasource.DataSource { return &dataCentersDataSource{} }

type dataCentersModel struct {
	Slug        types.String      `tfsdk:"slug"`
	Name        types.String      `tfsdk:"name"`
	RegionSlug  types.String      `tfsdk:"region_slug"`
	RegionName  types.String      `tfsdk:"region_name"`
	DataCenters []dataCenterModel `tfsdk:"data_centers"`
}

type dataCenterModel struct {
	Slug         types.String   `tfsdk:"slug"`
	Name         types.String   `tfsdk:"name"`
	RegionSlug   types.String   `tfsdk:"region_slug"`
	RegionName   types.String   `tfsdk:"region_name"`
	Capabilities []types.String `tfsdk:"capabilities"`
	S3URL        types.String   `tfsdk:"s3_url"`
	TenantID     types.String   `tfsdk:"tenant_id"`
	CustomerID   types.String   `tfsdk:"customer_id"`
}

func (d *dataCentersDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_data_centers"
}

func (d *dataCentersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	filter := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: description,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Contabo's data centres with their regions, what can be ordered there and their S3 addresses. " +
			"`region_slug` is what `contabo_object_storage` takes as `region`.",
		Attributes: map[string]schema.Attribute{
			"slug":        filter("Only the data centre with this short name, for example `EU1`."),
			"name":        filter("Only the data centre with this name, for example `European Union 1`."),
			"region_slug": filter("Only data centres in the region with this short name, for example `EU`."),
			"region_name": filter("Only data centres in the region with this name, for example `European Union`."),
			"data_centers": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The data centres found, in the order Contabo returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"slug":        schema.StringAttribute{Computed: true, MarkdownDescription: "Short name of the data centre, for example `EU1`."},
					"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the data centre, for example `European Union 1`."},
					"region_slug": schema.StringAttribute{Computed: true, MarkdownDescription: "Short name of its region, for example `EU`."},
					"region_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Name of its region, for example `European Union`."},
					"capabilities": schema.ListAttribute{
						Computed:            true,
						ElementType:         types.StringType,
						MarkdownDescription: "What can be ordered there: any of `VPS`, `VDS`, `Object-Storage` and `Private-Networking`.",
					},
					"s3_url":      schema.StringAttribute{Computed: true, MarkdownDescription: "Address S3 clients connect to for a storage there, for example `eu1-s3.contabo.com`."},
					"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
					"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
				}},
			},
		},
	}
}

func (d *dataCentersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state dataCentersModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	centers, err := listDataCenters(ctx, d.client, contabo.RetrieveDataCenterListParams{
		Slug:       state.Slug.ValueStringPointer(),
		Name:       state.Name.ValueStringPointer(),
		RegionSlug: state.RegionSlug.ValueStringPointer(),
		RegionName: state.RegionName.ValueStringPointer(),
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the data centres", err)
		return
	}
	state.DataCenters = make([]dataCenterModel, 0, len(centers))
	for _, center := range centers {
		capabilities := make([]types.String, 0, len(center.Capabilities))
		for _, capability := range center.Capabilities {
			capabilities = append(capabilities, types.StringValue(string(capability)))
		}
		state.DataCenters = append(state.DataCenters, dataCenterModel{
			Slug:         types.StringValue(center.Slug),
			Name:         types.StringValue(center.Name),
			RegionSlug:   types.StringValue(center.RegionSlug),
			RegionName:   types.StringValue(center.RegionName),
			Capabilities: capabilities,
			S3URL:        types.StringValue(center.S3Url),
			TenantID:     types.StringValue(center.TenantId),
			CustomerID:   types.StringValue(center.CustomerId),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func listDataCenters(ctx context.Context, client *contabo.ClientWithResponses, filter contabo.RetrieveDataCenterListParams) ([]contabo.DataCenterResponse, error) {
	return contabo.All(func(page, size *int64) ([]contabo.DataCenterResponse, contabo.PaginationMeta, error) {
		params := filter
		params.Page, params.Size = page, size
		reply, err := client.RetrieveDataCenterListWithResponse(ctx, &params)
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
}

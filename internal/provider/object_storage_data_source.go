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

const objectStorageStatusDescription = "State of the storage. `READY` means it can be used. While Contabo works on it: " +
	"`ORDER_PROCESSING`, `PROVISIONING`, `MANUAL_PROVISIONING`, `UPGRADING`. Waiting for you: `PENDING_PAYMENT`, " +
	"`VERIFICATION_REQUIRED`. Otherwise `CANCELLED`, `DISABLED`, `ERROR`, `LIMIT_EXCEEDED`, `PRODUCT_NOT_AVAILABLE` or `UNKNOWN`."

// objectStorageAttributes describes a storage that is only read. idGiven is
// true where the reader names it by its id and false where the id is part of
// the answer.
func objectStorageAttributes(idGiven bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Identifier of the object storage."}
	if idGiven {
		// An empty id would ask Contabo for the list of all storages.
		id.Validators = []validator.String{stringvalidator.LengthAtLeast(1)}
	}
	return map[string]schema.Attribute{
		"id":           id,
		"display_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Name shown in the customer panel."},
		"region_name":  schema.StringAttribute{Computed: true, MarkdownDescription: "Full name of the region, for example `European Union`."},
		"data_center":  schema.StringAttribute{Computed: true, MarkdownDescription: "Data centre the storage is in."},
		"status":       schema.StringAttribute{Computed: true, MarkdownDescription: objectStorageStatusDescription},
		"total_purchased_space_tb": schema.Float64Attribute{
			Computed: true, MarkdownDescription: "Space the storage has, in TB, including what automatic growth has bought."},
		"auto_scaling": schema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Automatic growth, by which Contabo buys more space by itself, at a cost.",
			Attributes: map[string]schema.Attribute{
				"state":         schema.StringAttribute{Computed: true, MarkdownDescription: "`enabled`, `disabled` or `error`."},
				"size_limit_tb": schema.Float64Attribute{Computed: true, MarkdownDescription: "Monthly limit in TB up to which Contabo buys space by itself."},
				"error_message": schema.StringAttribute{Computed: true, MarkdownDescription: "Why automatic growth does not work; empty when there is no fault."},
			},
		},
		"s3_url":       schema.StringAttribute{Computed: true, MarkdownDescription: "Address S3 clients connect to, as Contabo gives it, for example `eu1-s3.contabo.com`."},
		"s3_tenant_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Identifier that is part of the public address of a shared file. Needed for public sharing only."},
		"created_date": schema.StringAttribute{Computed: true, MarkdownDescription: "When the storage was created."},
		"cancel_date":  schema.StringAttribute{Computed: true, MarkdownDescription: "Day the storage ends. Null while it is not cancelled."},
		"tenant_id":    schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id":  schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

type objectStorageDataModel struct {
	objectStorageModel
	TotalPurchasedSpaceTB types.Float64                 `tfsdk:"total_purchased_space_tb"`
	AutoScaling           *objectStorageAutoScalingData `tfsdk:"auto_scaling"`
}

type objectStorageAutoScalingData struct {
	State        types.String  `tfsdk:"state"`
	SizeLimitTB  types.Float64 `tfsdk:"size_limit_tb"`
	ErrorMessage types.String  `tfsdk:"error_message"`
}

func objectStorageDataFromAPI(storage contabo.ObjectStorageResponse) objectStorageDataModel {
	return objectStorageDataModel{
		objectStorageModel:    objectStorageFromAPI(storage),
		TotalPurchasedSpaceTB: types.Float64Value(storage.TotalPurchasedSpaceTB),
		AutoScaling: &objectStorageAutoScalingData{
			State:        types.StringValue(string(storage.AutoScaling.State)),
			SizeLimitTB:  types.Float64Value(storage.AutoScaling.SizeLimitTB),
			ErrorMessage: types.StringValue(objectStorageAutoScalingError(storage.AutoScaling)),
		},
	}
}

type objectStorageDataSource struct{ objectStorageDataSourceClient }

var _ datasource.DataSourceWithConfigure = (*objectStorageDataSource)(nil)

func newObjectStorageDataSource() datasource.DataSource { return &objectStorageDataSource{} }

func (d *objectStorageDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_object_storage"
}

func (d *objectStorageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One object storage, found by its id. To find a storage by name or region, use `contabo_object_storages`.",
		Attributes:          objectStorageAttributes(true),
	}
}

func (d *objectStorageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config objectStorageDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	storage, err := readObjectStorage(ctx, d.client, config.ID.ValueString())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the object storage", err)
		return
	}
	state := objectStorageDataFromAPI(storage)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type objectStoragesDataSource struct{ objectStorageDataSourceClient }

var _ datasource.DataSourceWithConfigure = (*objectStoragesDataSource)(nil)

func newObjectStoragesDataSource() datasource.DataSource { return &objectStoragesDataSource{} }

type objectStoragesModel struct {
	DisplayName    types.String             `tfsdk:"display_name"`
	Region         types.String             `tfsdk:"region"`
	DataCenterName types.String             `tfsdk:"data_center_name"`
	S3TenantID     types.String             `tfsdk:"s3_tenant_id"`
	ObjectStorages []objectStorageDataModel `tfsdk:"object_storages"`
}

func (d *objectStoragesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_object_storages"
}

func (d *objectStoragesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All object storages of the account, or those that match every filter given.",
		Attributes: map[string]schema.Attribute{
			"display_name": schema.StringAttribute{Optional: true, MarkdownDescription: "Only storages with this name."},
			"region":       schema.StringAttribute{Optional: true, MarkdownDescription: "Only storages in this region: `EU`, `US-central` or `SIN`."},
			"data_center_name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only storages in this data centre, for example `European Union 2`.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"s3_tenant_id": schema.StringAttribute{Optional: true, MarkdownDescription: "Only the storage with this S3 tenant id."},
			"object_storages": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The object storages found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: objectStorageAttributes(false)},
			},
		},
	}
}

func (d *objectStoragesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state objectStoragesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	storages, err := contabo.All(func(page, size *int64) ([]contabo.ObjectStorageResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveObjectStorageListWithResponse(ctx, &contabo.RetrieveObjectStorageListParams{
			Page: page, Size: size,
			DisplayName:    state.DisplayName.ValueStringPointer(),
			Region:         state.Region.ValueStringPointer(),
			DataCenterName: state.DataCenterName.ValueStringPointer(),
			S3TenantId:     state.S3TenantID.ValueStringPointer(),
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
		apiFailure(&resp.Diagnostics, "list the object storages", err)
		return
	}

	state.ObjectStorages = make([]objectStorageDataModel, 0, len(storages))
	for _, storage := range storages {
		state.ObjectStorages = append(state.ObjectStorages, objectStorageDataFromAPI(storage))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

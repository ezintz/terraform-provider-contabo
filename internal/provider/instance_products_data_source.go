package provider

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type instanceProductsDataSource struct{ instanceDataClient }

var _ datasource.DataSourceWithConfigure = (*instanceProductsDataSource)(nil)

func newInstanceProductsDataSource() datasource.DataSource { return &instanceProductsDataSource{} }

type instanceProductsModel struct {
	InstanceID types.Int64            `tfsdk:"instance_id"`
	Products   []instanceProductModel `tfsdk:"products"`
}

type instanceProductModel struct {
	ProductID                              types.String  `tfsdk:"product_id"`
	Name                                   types.String  `tfsdk:"name"`
	FrontendName                           types.String  `tfsdk:"frontend_name"`
	Category                               types.String  `tfsdk:"category"`
	OfferID                                types.Int64   `tfsdk:"offer_id"`
	Current                                types.Bool    `tfsdk:"current"`
	RAMSizeGB                              types.Float64 `tfsdk:"ram_size_gb"`
	DiskSizeGB                             types.Float64 `tfsdk:"disk_size_gb"`
	CPUCores                               types.Int64   `tfsdk:"cpu_cores"`
	NetSpeed                               types.Int64   `tfsdk:"net_speed"`
	Snapshots                              types.Int64   `tfsdk:"snapshots"`
	VSPrice                                types.Float64 `tfsdk:"vs_price"`
	VSOriginalPrice                        types.Float64 `tfsdk:"vs_original_price"`
	UpgradeDiscount                        types.Int64   `tfsdk:"upgrade_discount"`
	WindowsPrice                           types.Float64 `tfsdk:"windows_price"`
	BackupPrice                            types.Float64 `tfsdk:"backup_price"`
	StorageExtensionPrice                  types.Float64 `tfsdk:"storage_extension_price"`
	LocationFeePrice                       types.Float64 `tfsdk:"location_fee_price"`
	AddonsPrice                            types.Float64 `tfsdk:"addons_price"`
	PriceDifferenceWithStorageExtension    types.Float64 `tfsdk:"price_difference_with_storage_extension"`
	PriceDifferenceWithoutStorageExtension types.Float64 `tfsdk:"price_difference_without_storage_extension"`
	HasStorageExtension                    types.Bool    `tfsdk:"has_storage_extension"`
	HasBackupAddon                         types.Bool    `tfsdk:"has_backup_addon"`
	HasWindows                             types.Bool    `tfsdk:"has_windows"`
	HasLocationFee                         types.Bool    `tfsdk:"has_location_fee"`
	StorageExtensionAvailable              types.Bool    `tfsdk:"storage_extension_available"`
	BackupAvailable                        types.Bool    `tfsdk:"backup_available"`
	LocationChangeRequired                 types.Bool    `tfsdk:"location_change_required"`
	LiveMigrationAvailable                 types.Bool    `tfsdk:"live_migration_available"`
	LiveMigrationDisabledReason            types.String  `tfsdk:"live_migration_disabled_reason"`
	RequiredConfirmations                  []string      `tfsdk:"required_confirmations"`
}

// decimal widens a price by way of its text: a direct conversion would turn
// 4.99 into 4.989999771118164.
func decimal(n *float64) types.Float64 {
	if n == nil {
		return types.Float64Null()
	}
	wide, _ := strconv.ParseFloat(strconv.FormatFloat(float64(*n), 'f', -1, 32), 64)
	return types.Float64Value(wide)
}

func instanceProductFromAPI(p contabo.InstanceProduct) instanceProductModel {
	confirmations := []string{}
	if p.RequiredConfirmations != nil {
		confirmations = append(confirmations, *p.RequiredConfirmations...)
	}
	return instanceProductModel{
		ProductID: types.StringValue(p.ProductId), Name: types.StringValue(p.Name),
		FrontendName: types.StringPointerValue(p.FrontendName), Category: types.StringValue(string(p.Category)),
		OfferID: types.Int64PointerValue(p.OfferId), Current: types.BoolValue(p.Current),
		RAMSizeGB: decimal(&p.RamSizeGb), DiskSizeGB: decimal(&p.DiskSizeGb),
		CPUCores: types.Int64Value(p.CpuCores), NetSpeed: types.Int64Value(p.NetSpeed), Snapshots: types.Int64Value(p.Snapshots),
		VSPrice: decimal(&p.VsPrice), VSOriginalPrice: decimal(p.VsOriginalPrice), UpgradeDiscount: types.Int64PointerValue(p.UpgradeDiscount),
		WindowsPrice: decimal(&p.WindowsPrice), BackupPrice: decimal(&p.BackupPrice),
		StorageExtensionPrice: decimal(&p.StorageExtensionPrice), LocationFeePrice: decimal(&p.LocationFeePrice),
		AddonsPrice:                            decimal(&p.AddonsPrice),
		PriceDifferenceWithStorageExtension:    decimal(p.PriceDifferenceWithStorageExtension),
		PriceDifferenceWithoutStorageExtension: decimal(p.PriceDifferenceWithoutStorageExtension),
		HasStorageExtension:                    types.BoolValue(p.HasStorageExtension), HasBackupAddon: types.BoolPointerValue(p.HasBackupAddon),
		HasWindows: types.BoolPointerValue(p.HasWindows), HasLocationFee: types.BoolPointerValue(p.HasLocationFee),
		StorageExtensionAvailable: types.BoolPointerValue(p.StorageExtensionAvailable), BackupAvailable: types.BoolPointerValue(p.BackupAvailable),
		LocationChangeRequired: types.BoolPointerValue(p.LocationChangeRequired), LiveMigrationAvailable: types.BoolPointerValue(p.LiveMigrationAvailable),
		LiveMigrationDisabledReason: types.StringPointerValue((*string)(p.LiveMigrationDisabledReason)),
		RequiredConfirmations:       confirmations,
	}
}

func (d *instanceProductsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_instance_products"
}

func (d *instanceProductsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	text := func(doc string) schema.Attribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: doc}
	}
	number := func(doc string) schema.Attribute {
		return schema.Int64Attribute{Computed: true, MarkdownDescription: doc}
	}
	amount := func(doc string) schema.Attribute {
		return schema.Float64Attribute{Computed: true, MarkdownDescription: doc}
	}
	yesNo := func(doc string) schema.Attribute {
		return schema.BoolAttribute{Computed: true, MarkdownDescription: doc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The products a server could be upgraded to, with their prices. This only informs: Contabo's API has no call " +
			"that takes the `offer_id`, so the upgrade itself is ordered in the customer panel. Prices are in the currency of the account.",
		Attributes: map[string]schema.Attribute{
			"instance_id": schema.Int64Attribute{Required: true, MarkdownDescription: "Id of the server."},
			"products": schema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "The products on offer, in the order Contabo returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"product_id":              text("Product, for example `V154`."),
					"name":                    text("Product in words."),
					"frontend_name":           text("Short name of the product."),
					"category":                text("Kind of product: `hdd`, `ssd`, `nvme`, `vds` or `performance`."),
					"offer_id":                number("Number of the upgrade offer. Not set for the product the server has now."),
					"current":                 yesNo("Whether this is the product the server has now."),
					"ram_size_gb":             amount("Memory in gigabytes."),
					"disk_size_gb":            amount("Size of the disk in gigabytes."),
					"cpu_cores":               number("Number of CPU cores."),
					"net_speed":               number("Network speed in Mbit/s."),
					"snapshots":               number("How many snapshots are included."),
					"vs_price":                amount("Base price of the server."),
					"vs_original_price":       amount("Gross price without add-ons, before the upgrade discount."),
					"upgrade_discount":        number("Discount on the offer in percent."),
					"windows_price":           amount("Additional price of a Windows licence."),
					"backup_price":            amount("Price of the automated backup."),
					"storage_extension_price": amount("Price of the storage extension."),
					"location_fee_price":      amount("Additional fee for the location."),
					"addons_price":            amount("Price of all active add-ons together."),
					"price_difference_with_storage_extension":    amount("What the upgrade costs in addition when the storage extension is chosen."),
					"price_difference_without_storage_extension": amount("What the upgrade costs in addition without the storage extension."),
					"has_storage_extension":                      yesNo("Whether the server has a storage extension."),
					"has_backup_addon":                           yesNo("Whether the server has the automated backup."),
					"has_windows":                                yesNo("Whether the server has the Windows add-on."),
					"has_location_fee":                           yesNo("Whether a location fee applies."),
					"storage_extension_available":                yesNo("Whether the storage extension can be chosen with this offer."),
					"backup_available":                           yesNo("Whether the automated backup can be chosen with this offer."),
					"location_change_required":                   yesNo("Whether the server would have to move, because the offer is not available where it is."),
					"live_migration_available":                   yesNo("Whether the data on the disk survives the upgrade."),
					"live_migration_disabled_reason": text("Why the data would not survive: `category_change`, `disk_downsize`, `windows_no_uefi`, " +
						"`additional_ssd` or `location_change_required`."),
					"required_confirmations": schema.ListAttribute{Computed: true, ElementType: types.StringType,
						MarkdownDescription: "What the customer has to agree to for this offer, for example `ip_change`."},
				}},
			},
		},
	}
}

func (d *instanceProductsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state instanceProductsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := d.client.RetrieveAvailableInstanceProductsWithResponse(ctx, state.InstanceID.ValueInt64(), &contabo.RetrieveAvailableInstanceProductsParams{})
	if err == nil && reply.JSON200 == nil {
		err = errNoData
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the products the server can be upgraded to", err)
		return
	}
	state.Products = make([]instanceProductModel, 0, len(reply.JSON200.Data))
	for _, product := range reply.JSON200.Data {
		state.Products = append(state.Products, instanceProductFromAPI(product))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

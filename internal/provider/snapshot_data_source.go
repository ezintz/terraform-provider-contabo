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

// snapshotAttributes describes a snapshot that is only read. idGiven is true
// where the reader names the snapshot by server and id and false where both
// are part of the answer.
func snapshotAttributes(idGiven bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Identifier of the snapshot, for example `snap1628603855`."}
	instanceID := schema.Int64Attribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Number of the server the snapshot belongs to."}
	if idGiven {
		// An empty id would ask Contabo for the list of all snapshots.
		id.Validators = []validator.String{stringvalidator.LengthAtLeast(1)}
		instanceID.Validators = []validator.Int64{int64validator.AtLeast(1)}
	}
	return map[string]schema.Attribute{
		"id":               id,
		"instance_id":      instanceID,
		"name":             schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the snapshot."},
		"description":      schema.StringAttribute{Computed: true, MarkdownDescription: "What the snapshot is for."},
		"created_date":     schema.StringAttribute{Computed: true, MarkdownDescription: "When the snapshot was taken."},
		"auto_delete_date": schema.StringAttribute{Computed: true, MarkdownDescription: "When Contabo deletes the snapshot by itself."},
		"image_id":         schema.StringAttribute{Computed: true, MarkdownDescription: "Identifier of the image the server was installed from when the snapshot was taken."},
		"image_name":       schema.StringAttribute{Computed: true, MarkdownDescription: "Name of that image."},
		"tenant_id":        schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id":      schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

type snapshotDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*snapshotDataSource)(nil)

func newSnapshotDataSource() datasource.DataSource { return &snapshotDataSource{} }

func (d *snapshotDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_snapshot"
}

func (d *snapshotDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One snapshot of a server, found by its id. To find a snapshot by name, use `contabo_snapshots`.",
		Attributes:          snapshotAttributes(true),
	}
}

func (d *snapshotDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config snapshotModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	snapshot, err := readSnapshot(ctx, d.client, config.InstanceID.ValueInt64(), config.ID.ValueString())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the snapshot", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &snapshot)...)
}

type snapshotsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*snapshotsDataSource)(nil)

func newSnapshotsDataSource() datasource.DataSource { return &snapshotsDataSource{} }

type snapshotsModel struct {
	InstanceID types.Int64     `tfsdk:"instance_id"`
	Name       types.String    `tfsdk:"name"`
	Snapshots  []snapshotModel `tfsdk:"snapshots"`
}

func (d *snapshotsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_snapshots"
}

func (d *snapshotsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All snapshots of one server, or those whose name contains a given text.",
		Attributes: map[string]schema.Attribute{
			"instance_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Number of the server.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"name": schema.StringAttribute{Optional: true, MarkdownDescription: "Only snapshots whose name contains this text."},
			"snapshots": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The snapshots found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: snapshotAttributes(false)},
			},
		},
	}
}

func (d *snapshotsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state snapshotsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	snapshots, err := contabo.All(func(page, size *int64) ([]contabo.SnapshotResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveSnapshotListWithResponse(ctx, state.InstanceID.ValueInt64(), &contabo.RetrieveSnapshotListParams{
			Page: page, Size: size, Name: state.Name.ValueStringPointer(),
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
		apiFailure(&resp.Diagnostics, "list the snapshots", err)
		return
	}

	state.Snapshots = make([]snapshotModel, 0, len(snapshots))
	for _, snapshot := range snapshots {
		state.Snapshots = append(state.Snapshots, snapshotFromAPI(snapshot))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

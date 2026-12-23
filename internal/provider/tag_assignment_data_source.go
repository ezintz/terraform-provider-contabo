package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// tagAssignmentAttributes describes an assignment that is only read. given is
// true where the reader names it and false where it is part of a list.
func tagAssignmentAttributes(given bool) map[string]schema.Attribute {
	attributes := map[string]schema.Attribute{
		"tag_id":        schema.Int64Attribute{Required: given, Computed: !given, MarkdownDescription: "Number of the tag."},
		"resource_type": schema.StringAttribute{Computed: true, MarkdownDescription: "What kind of object is tagged: " + taggableDoc + "."},
		"resource_id":   schema.StringAttribute{Required: given, Computed: !given, MarkdownDescription: "Id of the tagged object."},
		"tag_name":      schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the tag."},
		"resource_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the tagged object."},
		"tenant_id":     schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
	if given {
		attributes["resource_type"] = schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "What kind of object is tagged: " + taggableDoc + ".",
			Validators:          taggableValidators(),
		}
	}
	return attributes
}

type tagAssignmentDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*tagAssignmentDataSource)(nil)

func newTagAssignmentDataSource() datasource.DataSource { return &tagAssignmentDataSource{} }

func (d *tagAssignmentDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_tag_assignment"
}

func (d *tagAssignmentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One tag on one object. Reading it fails when the object does not carry the tag; " +
			"to find out what a tag is on, use `contabo_tag_assignments`.",
		Attributes: tagAssignmentAttributes(true),
	}
}

func (d *tagAssignmentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config tagAssignmentModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	assignment, err := readTagAssignment(ctx, d.client, config)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the tag assignment", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &assignment)...)
}

type tagAssignmentsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*tagAssignmentsDataSource)(nil)

func newTagAssignmentsDataSource() datasource.DataSource { return &tagAssignmentsDataSource{} }

type tagAssignmentsModel struct {
	TagID          types.Int64          `tfsdk:"tag_id"`
	ResourceType   types.String         `tfsdk:"resource_type"`
	TagAssignments []tagAssignmentModel `tfsdk:"tag_assignments"`
}

func (d *tagAssignmentsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_tag_assignments"
}

func (d *tagAssignmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Everything a tag is on.",
		Attributes: map[string]schema.Attribute{
			"tag_id": schema.Int64Attribute{Required: true, MarkdownDescription: "Number of the tag."},
			"resource_type": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only objects of this kind: " + taggableDoc + ".",
				Validators:          taggableValidators(),
			},
			"tag_assignments": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The assignments found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: tagAssignmentAttributes(false)},
			},
		},
	}
}

func (d *tagAssignmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state tagAssignmentsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	assignments, err := contabo.All(func(page, size *int64) ([]contabo.AssignmentResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveAssignmentListWithResponse(ctx, state.TagID.ValueInt64(), &contabo.RetrieveAssignmentListParams{
			Page: page, Size: size, ResourceType: state.ResourceType.ValueStringPointer(),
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
		apiFailure(&resp.Diagnostics, "list the tag assignments", err)
		return
	}
	state.TagAssignments = make([]tagAssignmentModel, 0, len(assignments))
	for _, assignment := range assignments {
		state.TagAssignments = append(state.TagAssignments, tagAssignmentFromAPI(assignment))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// tagAttributes describes a tag that is only read. idGiven is true where the
// reader names the tag by its id and false where the id is part of the answer.
func tagAttributes(idGiven bool) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":          schema.Int64Attribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Number Contabo gave the tag."},
		"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the tag."},
		"color":       schema.StringAttribute{Computed: true, MarkdownDescription: "Colour as six hexadecimal digits after a `#`."},
		"description": schema.StringAttribute{Computed: true, MarkdownDescription: "What the tag is for."},
		"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

type tagDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*tagDataSource)(nil)

func newTagDataSource() datasource.DataSource { return &tagDataSource{} }

func (d *tagDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_tag"
}

func (d *tagDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One tag, found by its id. To find a tag by name, use `contabo_tags`.",
		Attributes:          tagAttributes(true),
	}
}

func (d *tagDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config tagModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tag, err := readTag(ctx, d.client, config.ID.ValueInt64())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the tag", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &tag)...)
}

type tagsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*tagsDataSource)(nil)

func newTagsDataSource() datasource.DataSource { return &tagsDataSource{} }

type tagsModel struct {
	Name types.String `tfsdk:"name"`
	Tags []tagModel   `tfsdk:"tags"`
}

func (d *tagsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_tags"
}

func (d *tagsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All tags of the account, or those whose name contains a given text.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only tags whose name contains this text.",
			},
			"tags": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The tags found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: tagAttributes(false)},
			},
		},
	}
}

func (d *tagsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state tagsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tags, err := contabo.All(func(page, size *int64) ([]contabo.TagResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveTagListWithResponse(ctx, &contabo.RetrieveTagListParams{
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
		apiFailure(&resp.Diagnostics, "list the tags", err)
		return
	}

	state.Tags = make([]tagModel, 0, len(tags))
	for _, tag := range tags {
		state.Tags = append(state.Tags, tagFromAPI(tag))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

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

// imageAttributes describes an image that is only read. idGiven is true where
// the reader names the image by its id and false where the id is part of the
// answer.
func imageAttributes(idGiven bool) map[string]schema.Attribute {
	id := schema.StringAttribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Identifier of the image."}
	if idGiven {
		// An empty id would ask Contabo for the list of all images.
		id.Validators = []validator.String{stringvalidator.LengthAtLeast(1)}
	}
	return map[string]schema.Attribute{
		"id":                 id,
		"name":               schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the image."},
		"description":        schema.StringAttribute{Computed: true, MarkdownDescription: "What the image is."},
		"url":                schema.StringAttribute{Computed: true, MarkdownDescription: "Address the image was downloaded from."},
		"os_type":            schema.StringAttribute{Computed: true, MarkdownDescription: "Kind of operating system, for example `Linux` or `Windows`."},
		"version":            schema.StringAttribute{Computed: true, MarkdownDescription: "Version of what is in the image, for example of the operating system."},
		"format":             schema.StringAttribute{Computed: true, MarkdownDescription: "Format of the file: `qcow2` or `iso`."},
		"size_mb":            schema.Float64Attribute{Computed: true, MarkdownDescription: "Size of the image in MB."},
		"uploaded_size_mb":   schema.Float64Attribute{Computed: true, MarkdownDescription: "How much of the image Contabo has downloaded, in MB."},
		"status":             schema.StringAttribute{Computed: true, MarkdownDescription: "State of the download: `downloading`, `downloaded` or `error`. Only a downloaded image can be installed."},
		"error_message":      schema.StringAttribute{Computed: true, MarkdownDescription: "Why the download failed; empty when it did not."},
		"standard_image":     schema.BoolAttribute{Computed: true, MarkdownDescription: "`true` for an image Contabo provides, `false` for a custom one."},
		"gpu":                schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the image can be used on servers with a graphics processor."},
		"creation_date":      schema.StringAttribute{Computed: true, MarkdownDescription: "When the image was created."},
		"last_modified_date": schema.StringAttribute{Computed: true, MarkdownDescription: "When the image was last changed."},
		"tenant_id":          schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id":        schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

type imageDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*imageDataSource)(nil)

func newImageDataSource() datasource.DataSource { return &imageDataSource{} }

func (d *imageDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_image"
}

func (d *imageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One image, found by its id: one of Contabo's standard images or a custom one. " +
			"To find an image by name, use `contabo_images`.",
		Attributes: imageAttributes(true),
	}
}

func (d *imageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config imageModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	image, err := readImage(ctx, d.client, config.ID.ValueString())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the image", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &image)...)
}

type imagesDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*imagesDataSource)(nil)

func newImagesDataSource() datasource.DataSource { return &imagesDataSource{} }

type imagesModel struct {
	Name          types.String      `tfsdk:"name"`
	Search        types.String      `tfsdk:"search"`
	StandardImage types.Bool        `tfsdk:"standard_image"`
	GPU           types.Bool        `tfsdk:"gpu"`
	Images        []listedImageData `tfsdk:"images"`
}

type listedImageData struct {
	imageModel
	Tags []imageTagModel `tfsdk:"tags"`
}

type imageTagModel struct {
	ID   types.Int64  `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

func (d *imagesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_images"
}

func (d *imagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	listed := imageAttributes(false)
	listed["tags"] = schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Tags put on the image.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":   schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the tag."},
			"name": schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the tag."},
		}},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The images a server can be installed from: Contabo's standard images and your custom ones. " +
			"Use it to find the id of, for example, Ubuntu 24.04. Without a filter it returns all images; " +
			"several filters narrow the result together.",
		Attributes: map[string]schema.Attribute{
			"name":           schema.StringAttribute{Optional: true, MarkdownDescription: "Only images with this name, for example `ubuntu-24.04`. Contabo does the comparison."},
			"search":         schema.StringAttribute{Optional: true, MarkdownDescription: "Only images with this text in their name or type of operating system."},
			"standard_image": schema.BoolAttribute{Optional: true, MarkdownDescription: "`true` for Contabo's standard images only, `false` for custom images only. Both if left out."},
			"gpu":            schema.BoolAttribute{Optional: true, MarkdownDescription: "`true` for images that can be used on servers with a graphics processor, `false` for the others. Both if left out."},
			"images": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The images found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: listed},
			},
		},
	}
}

func (d *imagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state imagesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	images, err := contabo.All(func(page, size *int64) ([]contabo.ListImageResponseData, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveImageListWithResponse(ctx, &contabo.RetrieveImageListParams{
			Page: page, Size: size,
			Name:          state.Name.ValueStringPointer(),
			Search:        state.Search.ValueStringPointer(),
			StandardImage: state.StandardImage.ValueBoolPointer(),
			Gpu:           state.GPU.ValueBoolPointer(),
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
		apiFailure(&resp.Diagnostics, "list the images", err)
		return
	}

	state.Images = make([]listedImageData, 0, len(images))
	for _, image := range images {
		state.Images = append(state.Images, listedImageFromAPI(image))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func listedImageFromAPI(image contabo.ListImageResponseData) listedImageData {
	tags := make([]imageTagModel, 0, len(image.Tags))
	for _, tag := range image.Tags {
		tags = append(tags, imageTagModel{ID: types.Int64Value(int64(tag.TagId)), Name: types.StringValue(tag.TagName)})
	}
	return listedImageData{
		Tags: tags,
		imageModel: imageFromAPI(contabo.ImageResponse{
			ImageId:          image.ImageId,
			Name:             image.Name,
			Description:      image.Description,
			Url:              image.Url,
			OsType:           image.OsType,
			Version:          image.Version,
			Format:           contabo.ImageResponseFormat(image.Format),
			SizeMb:           image.SizeMb,
			UploadedSizeMb:   image.UploadedSizeMb,
			Status:           image.Status,
			ErrorMessage:     image.ErrorMessage,
			StandardImage:    image.StandardImage,
			Gpu:              image.Gpu,
			CreationDate:     image.CreationDate,
			LastModifiedDate: image.LastModifiedDate,
			TenantId:         contabo.ImageResponseTenantId(image.TenantId),
			CustomerId:       image.CustomerId,
		}),
	}
}

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// Contabo's API description does not list the values of an image's status.
// These two come from the documentation of Contabo's own Terraform provider,
// which knows downloading, downloaded and error.
const (
	imageDownloaded = "downloaded"
	imageFailed     = "error"
)

const imageCreateLimit = time.Hour

type imageResource struct{ resourceClient }

type imageResourceModel struct {
	imageModel
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

var (
	_ resource.ResourceWithConfigure   = (*imageResource)(nil)
	_ resource.ResourceWithImportState = (*imageResource)(nil)
)

func newImageResource() resource.Resource { return &imageResource{} }

func (r *imageResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_image"
}

func (r *imageResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixed := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replaces := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A custom image: a system image of your own that servers can be installed from. Contabo " +
			"downloads it from a public address; nothing is uploaded from this computer. Creating it waits until the " +
			"download is done and fails with Contabo's message if the download fails.\n\n" +
			"Custom images need Contabo's paid add-on for image storage, and all images together must fit into it " +
			"(see `contabo_image_stats`). Contabo accepts only uncompressed `.qcow2` and `.iso` files. " +
			"Contabo's standard images cannot be managed here; find them with `contabo_images`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Identifier Contabo gave the image. A server is installed from the image by this id.",
				PlanModifiers:       fixed,
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the image.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "What the image is for.",
			},
			"url": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Public address Contabo downloads the image from: a direct link to an uncompressed " +
					"`.qcow2` or `.iso` file. It is only used once, but changing it replaces the image, because Contabo " +
					"cannot download into an existing one.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`(?i)^https?://[^?#\s]+\.(qcow2|iso)(\?\S*)?$`),
						"must be an http or https link to a .qcow2 or .iso file"),
				},
				PlanModifiers: replaces,
			},
			"os_type": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "`Windows` for Microsoft Windows, `Linux` for every other system. A server installed " +
					"from an image with the wrong type may not work. Changing it replaces the image.",
				Validators:    []validator.String{stringvalidator.OneOf("Windows", "Linux")},
				PlanModifiers: replaces,
			},
			"version": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Version of what is in the image, for example of the operating system. Free text. " +
					"Changing it replaces the image.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: replaces,
			},
			"format": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Format of the file: `qcow2` or `iso`.",
				PlanModifiers:       fixed,
			},
			"size_mb":          schema.Float64Attribute{Computed: true, MarkdownDescription: "Size of the image in MB."},
			"uploaded_size_mb": schema.Float64Attribute{Computed: true, MarkdownDescription: "How much of the image Contabo has downloaded, in MB."},
			"status":           schema.StringAttribute{Computed: true, MarkdownDescription: "State of the download: `downloading`, `downloaded` or `error`."},
			"error_message":    schema.StringAttribute{Computed: true, MarkdownDescription: "Why the download failed; empty when it did not."},
			"standard_image": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether Contabo provides the image. Always `false` for an image made here.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"gpu": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the image can be used on servers with a graphics processor.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"creation_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the image was created.",
				PlanModifiers:       fixed,
			},
			"last_modified_date": schema.StringAttribute{Computed: true, MarkdownDescription: "When the image was last changed."},
			"tenant_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`.",
				PlanModifiers:       fixed,
			},
			"customer_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Customer number of the account.",
				PlanModifiers:       fixed,
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create:            true,
				CreateDescription: "How long to wait for Contabo to download the image, for example `30m`. One hour if left out.",
			}),
		},
	}
}

func (r *imageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan imageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit, diags := plan.Timeouts.Create(ctx, imageCreateLimit)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := contabo.CreateCustomImageRequest{
		Name:    plan.Name.ValueString(),
		Url:     plan.URL.ValueString(),
		OsType:  contabo.CreateCustomImageRequestOsType(plan.OSType.ValueString()),
		Version: plan.Version.ValueString(),
	}
	if description := plan.Description.ValueString(); description != "" {
		body.Description = &description
	}
	reply, err := r.client.CreateCustomImageWithResponse(ctx, &contabo.CreateCustomImageParams{}, body)
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the image", err)
		return
	}
	created, err := made(reply, reply.JSON201, func(e *contabo.CreateCustomImageResponse) []contabo.CreateCustomImageResponseData { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the image", err)
		return
	}

	// Saved before the wait: an image whose download fails still exists and
	// takes up storage, and OpenTofu must know it to replace it.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ImageId)...)

	var current imageModel
	err = waitFor(ctx, limit, "the download of image "+created.ImageId, func(ctx context.Context) (bool, error) {
		image, err := readImage(ctx, r.client, created.ImageId)
		if err != nil {
			return false, err
		}
		current = image
		switch strings.ToLower(image.Status.ValueString()) {
		case imageDownloaded:
			return true, nil
		case imageFailed:
			return false, fmt.Errorf("the download failed: %s", image.ErrorMessage.ValueString())
		default:
			return false, nil
		}
	})
	if err != nil {
		if status := current.Status.ValueString(); status != "" {
			err = fmt.Errorf("%w (last status: %s)", err, status)
		}
		apiFailure(&resp.Diagnostics, "create the image", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &imageResourceModel{imageModel: current, Timeouts: plan.Timeouts})...)
}

func (r *imageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state imageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := readImage(ctx, r.client, state.ID.ValueString())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the image", err)
		return
	}
	if current.StandardImage.ValueBool() {
		resp.Diagnostics.AddError("Not a custom image",
			fmt.Sprintf("Image %s (%s) is one of Contabo's standard images, which cannot be changed or deleted. "+
				"Read it with the data source contabo_image instead.", current.ID.ValueString(), current.Name.ValueString()))
		return
	}
	state.imageModel = current
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *imageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan imageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := plan.ID.ValueString()

	body := contabo.UpdateCustomImageRequest{
		Name:        plan.Name.ValueStringPointer(),
		Description: plan.Description.ValueStringPointer(),
	}
	if _, err := r.client.UpdateImageWithResponse(ctx, id, &contabo.UpdateImageParams{}, body); err != nil {
		apiFailure(&resp.Diagnostics, "change the image", err)
		return
	}

	current, err := readImage(ctx, r.client, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the image after changing it", err)
		return
	}
	plan.imageModel = current
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *imageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteImageWithResponse(ctx, id.ValueString(), &contabo.DeleteImageParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the image", err)
	}
}

func (r *imageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !imageID.MatchString(req.ID) {
		resp.Diagnostics.AddError("Not an image id",
			"An image is imported by its id, for example `tofu import contabo_image.rocky 9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

var imageID = regexp.MustCompile(`^[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)

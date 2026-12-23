package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

const objectStorageKeysInState = "The secret key is stored in OpenTofu's state file, so protect that file."

// objectStorageCredentialAttributes describes a pair of keys that is only
// read. idGiven is true where the reader names it by storage and id and false
// where both are part of the answer.
func objectStorageCredentialAttributes(idGiven bool) map[string]schema.Attribute {
	id := schema.Int64Attribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Number Contabo gave the pair of keys."}
	storageID := schema.StringAttribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Identifier of the object storage the keys open."}
	if idGiven {
		id.Validators = []validator.Int64{int64validator.AtLeast(1)}
		storageID.Validators = []validator.String{stringvalidator.LengthAtLeast(1)}
	}
	return map[string]schema.Attribute{
		"id":                id,
		"object_storage_id": storageID,
		"display_name":      schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the object storage."},
		"region_name":       schema.StringAttribute{Computed: true, MarkdownDescription: "Full name of the storage's region, for example `European Union`."},
		"access_key":        schema.StringAttribute{Computed: true, MarkdownDescription: "S3 access key, the public half."},
		"secret_key":        schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "S3 secret key."},
		"tenant_id":         schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id":       schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

func objectStorageUserIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "Identifier of the user the keys belong to.",
		Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
	}
}

type objectStorageCredentialDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*objectStorageCredentialDataSource)(nil)

func newObjectStorageCredentialDataSource() datasource.DataSource {
	return &objectStorageCredentialDataSource{}
}

type objectStorageCredentialDataModel struct {
	objectStorageCredentialModel
	UserID types.String `tfsdk:"user_id"`
}

func (d *objectStorageCredentialDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_object_storage_credential"
}

func (d *objectStorageCredentialDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := objectStorageCredentialAttributes(true)
	attributes["user_id"] = objectStorageUserIDAttribute()
	resp.Schema = schema.Schema{
		MarkdownDescription: "The S3 access key and secret key a user has for an object storage, found by their number. " +
			"To find them without it, use `contabo_object_storage_credentials`. " + objectStorageKeysInState,
		Attributes: attributes,
	}
}

func (d *objectStorageCredentialDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state objectStorageCredentialDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, storageID := state.ID.ValueInt64(), state.ObjectStorageID
	credential, err := readObjectStorageCredential(ctx, d.client, state.UserID.ValueString(), storageID.ValueString(), id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the keys of the object storage", err)
		return
	}
	state.objectStorageCredentialModel = objectStorageCredentialFromAPI(id, credential)
	state.ObjectStorageID = storageID
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type objectStorageCredentialsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*objectStorageCredentialsDataSource)(nil)

func newObjectStorageCredentialsDataSource() datasource.DataSource {
	return &objectStorageCredentialsDataSource{}
}

type objectStorageCredentialsModel struct {
	UserID          types.String                   `tfsdk:"user_id"`
	ObjectStorageID types.String                   `tfsdk:"object_storage_id"`
	RegionName      types.String                   `tfsdk:"region_name"`
	DisplayName     types.String                   `tfsdk:"display_name"`
	Credentials     []objectStorageCredentialModel `tfsdk:"object_storage_credentials"`
}

func (d *objectStorageCredentialsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_object_storage_credentials"
}

func (d *objectStorageCredentialsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The S3 access keys and secret keys a user has, for all object storages or for those that match " +
			"every filter given. " + objectStorageKeysInState,
		Attributes: map[string]schema.Attribute{
			"user_id":           objectStorageUserIDAttribute(),
			"object_storage_id": schema.StringAttribute{Optional: true, MarkdownDescription: "Only keys for the object storage with this identifier."},
			"region_name":       schema.StringAttribute{Optional: true, MarkdownDescription: "Only keys for storages in this region, by its full name, for example `European Union`."},
			"display_name":      schema.StringAttribute{Optional: true, MarkdownDescription: "Only keys for storages with this name."},
			"object_storage_credentials": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The keys found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: objectStorageCredentialAttributes(false)},
			},
		},
	}
}

func (d *objectStorageCredentialsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state objectStorageCredentialsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	credentials, err := contabo.All(func(page, size *int64) ([]objectStorageCredentialModel, contabo.PaginationMeta, error) {
		reply, err := d.client.ListObjectStorageCredentialsWithResponse(ctx, state.UserID.ValueString(), &contabo.ListObjectStorageCredentialsParams{
			Page: page, Size: size,
			ObjectStorageId: state.ObjectStorageID.ValueStringPointer(),
			RegionName:      state.RegionName.ValueStringPointer(),
			DisplayName:     state.DisplayName.ValueStringPointer(),
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		ids, err := objectStorageCredentialIDs(reply.Body)
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		found := make([]objectStorageCredentialModel, 0, len(ids))
		for i, credential := range reply.JSON200.Data {
			found = append(found, objectStorageCredentialFromAPI(ids[i], credential))
		}
		return found, reply.JSON200.UnderscorePagination, nil
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the keys of the object storages", err)
		return
	}
	state.Credentials = credentials
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// objectStorageCredentialIDs reads the ids from the raw answer, because the
// client rounds large ones.
func objectStorageCredentialIDs(body []byte) ([]int64, error) {
	var answer struct {
		Data []struct {
			CredentialID int64 `json:"credentialId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("the numbers of the keys cannot be read: %w", err)
	}
	ids := make([]int64, 0, len(answer.Data))
	for _, item := range answer.Data {
		ids = append(ids, item.CredentialID)
	}
	return ids, nil
}

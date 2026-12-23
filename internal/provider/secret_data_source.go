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

// secretAttributes describes a secret that is only read. idGiven is true
// where the reader names the secret by its id.
func secretAttributes(idGiven bool) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":          schema.Int64Attribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Number Contabo gave the secret."},
		"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the secret."},
		"type":        schema.StringAttribute{Computed: true, MarkdownDescription: "`password` or `ssh`."},
		"value":       schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "The password or public SSH key, as Contabo returns it."},
		"created_at":  schema.StringAttribute{Computed: true, MarkdownDescription: "When the secret was created."},
		"updated_at":  schema.StringAttribute{Computed: true, MarkdownDescription: "When the secret was last changed."},
		"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

type secretDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*secretDataSource)(nil)

func newSecretDataSource() datasource.DataSource { return &secretDataSource{} }

func (d *secretDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_secret"
}

func (d *secretDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One secret (a password or public SSH key kept at Contabo), found by its id. " +
			"To find a secret by name, use `contabo_secrets`.",
		Attributes: secretAttributes(true),
	}
}

func (d *secretDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config secretFields
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	secret, err := readSecret(ctx, d.client, config.ID.ValueInt64())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the secret", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &secret)...)
}

type secretsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*secretsDataSource)(nil)

func newSecretsDataSource() datasource.DataSource { return &secretsDataSource{} }

type secretsModel struct {
	Name    types.String   `tfsdk:"name"`
	Type    types.String   `tfsdk:"type"`
	Secrets []secretFields `tfsdk:"secrets"`
}

func (d *secretsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_secrets"
}

func (d *secretsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All secrets (passwords and public SSH keys kept at Contabo) of the account, or " +
			"those that match a name or type.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only secrets whose name contains this text.",
			},
			"type": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only secrets of this type: `password` or `ssh`.",
				Validators:          []validator.String{stringvalidator.OneOf("password", "ssh")},
			},
			"secrets": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The secrets found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: secretAttributes(false)},
			},
		},
	}
}

func (d *secretsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state secretsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var kind *contabo.RetrieveSecretListParamsType
	if !state.Type.IsNull() {
		kind = new(contabo.RetrieveSecretListParamsType(state.Type.ValueString()))
	}

	secrets, err := contabo.All(func(page, size *int64) ([]contabo.SecretResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveSecretListWithResponse(ctx, &contabo.RetrieveSecretListParams{
			Page: page, Size: size, Name: state.Name.ValueStringPointer(), Type: kind,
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
		apiFailure(&resp.Diagnostics, "list the secrets", err)
		return
	}

	state.Secrets = make([]secretFields, 0, len(secrets))
	for _, secret := range secrets {
		state.Secrets = append(state.Secrets, secretFromAPI(secret))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

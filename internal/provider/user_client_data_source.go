package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type userClientDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*userClientDataSource)(nil)

func newUserClientDataSource() datasource.DataSource { return &userClientDataSource{} }

type userClientModel struct {
	ID         types.String `tfsdk:"id"`
	ClientID   types.String `tfsdk:"client_id"`
	Secret     types.String `tfsdk:"secret"`
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
}

func (d *userClientDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_user_client"
}

func (d *userClientDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The API client: the client id and client secret with which tools, this provider " +
			"included, log in to Contabo's API. **Reading it writes the client secret into the state file.**",
		Attributes: map[string]schema.Attribute{
			"id":          schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's own identifier of the client. It is not used to log in."},
			"client_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "The client id to log in with, for example `DE-54321`."},
			"secret":      schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "The client secret to log in with."},
			"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: accountTenantText},
			"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: accountCustomerText},
		},
	}
}

func (d *userClientDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	reply, err := d.client.RetrieveUserClientWithResponse(ctx, &contabo.RetrieveUserClientParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the API client", err)
		return
	}
	client, err := one(reply.JSON200, func(e *contabo.FindClientResponse) []contabo.ClientResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the API client", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &userClientModel{
		ID:         types.StringValue(client.Id),
		ClientID:   types.StringValue(client.ClientId),
		Secret:     types.StringValue(client.Secret),
		TenantID:   types.StringValue(client.TenantId),
		CustomerID: types.StringValue(client.CustomerId),
	})...)
}

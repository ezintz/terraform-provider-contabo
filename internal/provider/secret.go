package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// secretFields is what Contabo reports about a secret. The resource and the
// data sources each add their own attributes around it.
type secretFields struct {
	ID         types.Int64  `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Type       types.String `tfsdk:"type"`
	Value      types.String `tfsdk:"value"`
	CreatedAt  types.String `tfsdk:"created_at"`
	UpdatedAt  types.String `tfsdk:"updated_at"`
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
}

func secretFromAPI(secret contabo.SecretResponse) secretFields {
	return secretFields{
		// The description types the id as a plain "number" here and as a
		// 64-bit integer where it is a path parameter.
		ID:         types.Int64Value(int64(secret.SecretId)),
		Name:       types.StringValue(secret.Name),
		Type:       types.StringValue(string(secret.Type)),
		Value:      types.StringValue(secret.Value),
		CreatedAt:  types.StringValue(secret.CreatedAt.Format(time.RFC3339)),
		UpdatedAt:  secretChanged(secret),
		TenantID:   types.StringValue(secret.TenantId),
		CustomerID: types.StringValue(secret.CustomerId),
	}
}

func readSecret(ctx context.Context, client *contabo.ClientWithResponses, id int64) (secretFields, error) {
	reply, err := client.RetrieveSecretWithResponse(ctx, id, &contabo.RetrieveSecretParams{})
	if err != nil {
		return secretFields{}, err
	}
	secret, err := one(reply.JSON200, func(e *contabo.FindSecretResponse) []contabo.SecretResponse { return e.Data })
	if err != nil {
		return secretFields{}, err
	}
	return secretFromAPI(secret), nil
}

// secretChanged is null for a secret that was never changed: Contabo sends
// null then, which the client reads as the zero time.
func secretChanged(secret contabo.SecretResponse) types.String {
	if secret.UpdatedAt.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(secret.UpdatedAt.Format(time.RFC3339))
}

// secretListed is a secret as the list returns it: without its value.
type secretListed struct {
	ID         types.Int64  `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Type       types.String `tfsdk:"type"`
	CreatedAt  types.String `tfsdk:"created_at"`
	UpdatedAt  types.String `tfsdk:"updated_at"`
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
}

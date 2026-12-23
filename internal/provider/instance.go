package provider

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// instanceFields is what Contabo reports about a server, for the resource and
// both data sources alike.
type instanceFields struct {
	ID            types.Int64  `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	DisplayName   types.String `tfsdk:"display_name"`
	TenantID      types.String `tfsdk:"tenant_id"`
	CustomerID    types.String `tfsdk:"customer_id"`
	DataCenter    types.String `tfsdk:"data_center"`
	Region        types.String `tfsdk:"region"`
	RegionName    types.String `tfsdk:"region_name"`
	ProductID     types.String `tfsdk:"product_id"`
	ProductName   types.String `tfsdk:"product_name"`
	ProductType   types.String `tfsdk:"product_type"`
	ImageID       types.String `tfsdk:"image_id"`
	OSType        types.String `tfsdk:"os_type"`
	DefaultUser   types.String `tfsdk:"default_user"`
	ApplicationID types.String `tfsdk:"application_id"`
	SSHKeys       types.Set    `tfsdk:"ssh_keys"`
	IPConfig      types.Object `tfsdk:"ip_config"`
	AdditionalIPs types.List   `tfsdk:"additional_ips"`
	MACAddress    types.String `tfsdk:"mac_address"`
	RAMMB         types.Int64  `tfsdk:"ram_mb"`
	CPUCores      types.Int64  `tfsdk:"cpu_cores"`
	DiskMB        types.Int64  `tfsdk:"disk_mb"`
	CreatedDate   types.String `tfsdk:"created_date"`
	CancelDate    types.String `tfsdk:"cancel_date"`
	Status        types.String `tfsdk:"status"`
	ErrorMessage  types.String `tfsdk:"error_message"`
	VHostID       types.Int64  `tfsdk:"v_host_id"`
	VHostNumber   types.Int64  `tfsdk:"v_host_number"`
	VHostName     types.String `tfsdk:"v_host_name"`
	AddOns        types.List   `tfsdk:"add_ons"`
	GPUVendor     types.String `tfsdk:"gpu_vendor"`
	GPUModel      types.String `tfsdk:"gpu_model"`
}

var (
	addressType  = types.ObjectType{AttrTypes: map[string]attr.Type{"ip": types.StringType, "netmask_cidr": types.Int64Type, "gateway": types.StringType}}
	ipConfigType = types.ObjectType{AttrTypes: map[string]attr.Type{"v4": addressType, "v6": addressType}}
	extraIPType  = types.ObjectType{AttrTypes: map[string]attr.Type{"v4": addressType}}
	addOnType    = types.ObjectType{AttrTypes: map[string]attr.Type{"id": types.Int64Type, "quantity": types.Int64Type}}
)

func address(ip string, netmask int32, gateway string) attr.Value {
	return types.ObjectValueMust(addressType.AttrTypes, map[string]attr.Value{
		"ip": types.StringValue(ip), "netmask_cidr": types.Int64Value(int64(netmask)), "gateway": types.StringValue(gateway),
	})
}

func instanceFromAPI(i contabo.InstanceResponse) instanceFields {
	keys := make([]attr.Value, 0, len(i.SshKeys))
	for _, key := range i.SshKeys {
		keys = append(keys, types.Int64Value(key))
	}
	extraIPs := make([]attr.Value, 0, len(i.AdditionalIps))
	for _, extra := range i.AdditionalIps {
		extraIPs = append(extraIPs, types.ObjectValueMust(extraIPType.AttrTypes, map[string]attr.Value{
			"v4": address(extra.V4.Ip, extra.V4.NetmaskCidr, extra.V4.Gateway),
		}))
	}
	addOns := make([]attr.Value, 0, len(i.AddOns))
	for _, addOn := range i.AddOns {
		addOns = append(addOns, types.ObjectValueMust(addOnType.AttrTypes, map[string]attr.Value{
			"id": types.Int64Value(addOn.Id), "quantity": types.Int64Value(addOn.Quantity),
		}))
	}
	v4, v6 := i.IpConfig.V4, i.IpConfig.V6
	return instanceFields{
		ID:            types.Int64Value(i.InstanceId),
		Name:          types.StringValue(i.Name),
		DisplayName:   types.StringValue(i.DisplayName),
		TenantID:      types.StringValue(string(i.TenantId)),
		CustomerID:    types.StringValue(i.CustomerId),
		DataCenter:    types.StringValue(i.DataCenter),
		Region:        types.StringValue(i.Region),
		RegionName:    types.StringValue(i.RegionName),
		ProductID:     types.StringValue(i.ProductId),
		ProductName:   types.StringValue(i.ProductName),
		ProductType:   types.StringValue(string(i.ProductType)),
		ImageID:       types.StringPointerValue(i.ImageId),
		OSType:        types.StringValue(i.OsType),
		DefaultUser:   types.StringPointerValue((*string)(i.DefaultUser)),
		ApplicationID: types.StringValue(i.ApplicationId),
		SSHKeys:       types.SetValueMust(types.Int64Type, keys),
		IPConfig: types.ObjectValueMust(ipConfigType.AttrTypes, map[string]attr.Value{
			"v4": address(v4.Ip, v4.NetmaskCidr, v4.Gateway), "v6": address(v6.Ip, v6.NetmaskCidr, v6.Gateway),
		}),
		AdditionalIPs: types.ListValueMust(extraIPType, extraIPs),
		MACAddress:    types.StringValue(i.MacAddress),
		RAMMB:         types.Int64Value(int64(i.RamMb)),
		CPUCores:      types.Int64Value(i.CpuCores),
		DiskMB:        types.Int64Value(int64(i.DiskMb)),
		CreatedDate:   types.StringValue(i.CreatedDate.Format("2006-01-02T15:04:05Z07:00")),
		CancelDate:    cancelDate(i.CancelDate),
		Status:        types.StringValue(string(i.Status)),
		ErrorMessage:  types.StringPointerValue(i.ErrorMessage),
		VHostID:       types.Int64Value(i.VHostId),
		VHostNumber:   types.Int64Value(i.VHostNumber),
		VHostName:     types.StringValue(i.VHostName),
		AddOns:        types.ListValueMust(addOnType, addOns),
		GPUVendor:     types.StringPointerValue(i.GpuVendor),
		GPUModel:      types.StringPointerValue(i.GpuModel),
	}
}

func cancelDate(date openapi_types.Date) types.String {
	if date.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(date.String())
}

func readInstance(ctx context.Context, client *contabo.ClientWithResponses, id int64) (contabo.InstanceResponse, error) {
	reply, err := client.RetrieveInstanceWithResponse(ctx, id, &contabo.RetrieveInstanceParams{})
	if err != nil {
		return contabo.InstanceResponse{}, err
	}
	return one(reply.JSON200, func(e *contabo.FindInstanceResponse) []contabo.InstanceResponse { return e.Data })
}

// toleratingNoCancelDate returns a client that can read a server nobody has
// cancelled. The description demands a cancel date but allows an empty one,
// and the generated client fails on an empty date, which would make every
// ordinary server unreadable. An empty or null date becomes year 1, which is
// what cancelDate takes for "not cancelled".
func toleratingNoCancelDate(client *contabo.ClientWithResponses) *contabo.ClientWithResponses {
	if client == nil {
		return nil
	}
	plain, ok := client.ClientInterface.(*contabo.Client)
	if !ok {
		return client
	}
	tolerant := *plain
	tolerant.Client = cancelDateFiller{plain.Client}
	return &contabo.ClientWithResponses{ClientInterface: &tolerant}
}

type cancelDateFiller struct{ next contabo.HttpRequestDoer }

// Inside a text value the quotes would be escaped, so this matches the field
// only.
var noCancelDate = regexp.MustCompile(`"cancelDate"\s*:\s*(""|null)`)

func (f cancelDateFiller) Do(req *http.Request) (*http.Response, error) {
	resp, err := f.next.Do(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	body = noCancelDate.ReplaceAll(body, []byte(`"cancelDate":"0001-01-01"`))
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	return resp, nil
}

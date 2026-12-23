package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// DNS zones, their records and reverse DNS.
func dnsObjects() objects {
	return objects{
		resources: []func() resource.Resource{
			newDNSZoneResource, newDNSRecordResource, newDNSRecordsResource, newPTRRecordResource,
		},
		dataSources: []func() datasource.DataSource{
			newDNSZoneDataSource, newDNSZonesDataSource, newDNSRecordsDataSource,
			newPTRRecordDataSource, newPTRRecordsDataSource,
		},
	}
}

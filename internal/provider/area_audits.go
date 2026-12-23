package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// Contabo keeps one audit log per kind of object, 17 in all, and they differ
// only in the fields that name the object an entry is about. Each log is one
// entry in this list; audit_data_source.go turns an entry into a data source.
var auditLogs = []auditLog{
	{
		typeName: "contabo_image_audits", of: "custom images",
		subjects: []auditSubject{{attribute: "image_id", field: "imageId", filter: true, doc: "Id of the image."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveImageAuditsListWithResponse(ctx, &contabo.RetrieveImageAuditsListParams{
				Page: f.page, Size: f.size, ImageId: f.text["image_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_instance_action_audits", of: "what was done to servers: starts, stops, restarts, shutdowns, rescue boots and password resets",
		subjects: []auditSubject{{attribute: "instance_id", field: "instanceId", number: true, filter: true, doc: "Id of the server."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveInstancesActionsAuditsListWithResponse(ctx, &contabo.RetrieveInstancesActionsAuditsListParams{
				Page: f.page, Size: f.size, InstanceId: f.number["instance_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_instance_audits", of: "servers",
		subjects: []auditSubject{{attribute: "instance_id", field: "instanceId", number: true, filter: true, doc: "Id of the server."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveInstancesAuditsListWithResponse(ctx, &contabo.RetrieveInstancesAuditsListParams{
				Page: f.page, Size: f.size, InstanceId: f.number["instance_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_snapshot_audits", of: "snapshots",
		subjects: []auditSubject{
			{attribute: "instance_id", field: "instanceId", number: true, filter: true, doc: "Id of the server the snapshot was taken of."},
			{attribute: "snapshot_id", field: "snapshotId", filter: true, doc: "Id of the snapshot."},
		},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveSnapshotsAuditsListWithResponse(ctx, &contabo.RetrieveSnapshotsAuditsListParams{
				Page: f.page, Size: f.size, InstanceId: f.number["instance_id"], SnapshotId: f.text["snapshot_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_dns_record_audits", of: "DNS records",
		subjects: []auditSubject{
			{attribute: "record_id", field: "recordId", number: true, filter: true, doc: "Id of the record."},
			{attribute: "zone_name", field: "zoneName", doc: "Name of the zone the record is in."},
		},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveRecordAuditsListWithResponse(ctx, &contabo.RetrieveRecordAuditsListParams{
				Page: f.page, Size: f.size, RecordId: f.number["record_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_dns_zone_audits", of: "DNS zones",
		subjects: []auditSubject{{attribute: "zone_name", field: "name", filter: true, doc: "Name of the zone."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveDnsAuditsListWithResponse(ctx, &contabo.RetrieveDnsAuditsListParams{
				Page: f.page, Size: f.size, Name: f.text["zone_name"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_domain_audits", of: "domain registrations",
		subjects: []auditSubject{{attribute: "domain", field: "domain", filter: true, doc: "Name of the domain."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveDomainsAuditsListWithResponse(ctx, &contabo.RetrieveDomainsAuditsListParams{
				Page: f.page, Size: f.size, Domain: f.text["domain"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_domain_handle_audits", of: "domain contact handles",
		subjects: []auditSubject{{attribute: "handle_id", field: "handleId", filter: true, doc: "Id of the handle."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveHandlesAuditsListWithResponse(ctx, &contabo.RetrieveHandlesAuditsListParams{
				Page: f.page, Size: f.size, HandleId: f.text["handle_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_firewall_audits", of: "firewalls",
		subjects: []auditSubject{{attribute: "firewall_id", field: "firewallId", filter: true, doc: "Id of the firewall."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveFirewallAuditsListWithResponse(ctx, &contabo.RetrieveFirewallAuditsListParams{
				Page: f.page, Size: f.size, FirewallId: f.text["firewall_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_object_storage_audits", of: "object storages",
		subjects: []auditSubject{{attribute: "object_storage_id", field: "objectStorageId", filter: true, doc: "Id of the object storage."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveObjectStorageAuditsListWithResponse(ctx, &contabo.RetrieveObjectStorageAuditsListParams{
				Page: f.page, Size: f.size, ObjectStorageId: f.text["object_storage_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_private_network_audits", of: "private networks",
		subjects: []auditSubject{{attribute: "private_network_id", field: "privateNetworkId", number: true, filter: true, doc: "Id of the private network."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrievePrivateNetworkAuditsListWithResponse(ctx, &contabo.RetrievePrivateNetworkAuditsListParams{
				Page: f.page, Size: f.size, PrivateNetworkId: f.number["private_network_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_role_audits", of: "roles",
		subjects: []auditSubject{{attribute: "role_id", field: "roleId", number: true, filter: true, doc: "Id of the role."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveRoleAuditsListWithResponse(ctx, &contabo.RetrieveRoleAuditsListParams{
				Page: f.page, Size: f.size, RoleId: f.number["role_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_secret_audits", of: "secrets (passwords and SSH keys)",
		subjects: []auditSubject{{attribute: "secret_id", field: "secretId", number: true, filter: true, doc: "Id of the secret."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveSecretAuditsListWithResponse(ctx, &contabo.RetrieveSecretAuditsListParams{
				Page: f.page, Size: f.size, SecretId: f.number["secret_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_tag_assignment_audits", of: "tag assignments: which tag was put on or taken off which object",
		subjects: []auditSubject{
			{attribute: "tag_id", field: "tagId", number: true, filter: true, doc: "Id of the tag."},
			{attribute: "resource_id", field: "resourceId", filter: true, doc: "Id of the object the tag was put on or taken off."},
			{attribute: "resource_type", field: "resourceType", doc: "Kind of that object, for example `instance`."},
		},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveAssignmentsAuditsListWithResponse(ctx, &contabo.RetrieveAssignmentsAuditsListParams{
				Page: f.page, Size: f.size, TagId: f.number["tag_id"], ResourceId: f.text["resource_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_tag_audits", of: "tags",
		subjects: []auditSubject{{attribute: "tag_id", field: "tagId", number: true, filter: true, doc: "Id of the tag."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveTagAuditsListWithResponse(ctx, &contabo.RetrieveTagAuditsListParams{
				Page: f.page, Size: f.size, TagId: f.number["tag_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_user_audits", of: "users",
		subjects: []auditSubject{{attribute: "user_id", field: "userId", filter: true, doc: "Id of the user."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveUserAuditsListWithResponse(ctx, &contabo.RetrieveUserAuditsListParams{
				Page: f.page, Size: f.size, UserId: f.text["user_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
	{
		typeName: "contabo_vip_audits", of: "VIP addresses",
		subjects: []auditSubject{{attribute: "vip_id", field: "vipId", filter: true, doc: "Id of the VIP address."}},
		fetch: func(ctx context.Context, c *contabo.ClientWithResponses, f auditFilters) ([]byte, error) {
			return body(c.RetrieveVipAuditsListWithResponse(ctx, &contabo.RetrieveVipAuditsListParams{
				Page: f.page, Size: f.size, VipId: f.text["vip_id"],
				RequestId: f.requestID, ChangedBy: f.changedBy, StartDate: f.startDate, EndDate: f.endDate,
			}))
		},
	},
}

func auditObjects() objects {
	var all objects
	for _, log := range auditLogs {
		all.dataSources = append(all.dataSources, func() datasource.DataSource { return &auditDataSource{log: log} })
	}
	return all
}

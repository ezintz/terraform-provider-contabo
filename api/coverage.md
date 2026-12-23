# Which object calls which operation

Written by `make coverage` from Contabo's API description and the provider's source; do not edit.
Each operation is followed by the files in `internal/provider` that call it, which are named after the
resource (`_resource`), data source (`_data_source`) or ephemeral resource (`_ephemeral`) they hold.

## Check Collection Templates

- `GET /v1/troubleshooting/check-collection-templates` (listExtCheckCollectionTemplates): **not yet used**
- `GET /v1/troubleshooting/check-collection-templates/{checkCollectionTemplateId}` (getExtCheckCollectionTemplate): **not yet used**

## Check Collections

- `GET /v1/troubleshooting/check-collections` (listExtCheckCollections): **not yet used**
- `POST /v1/troubleshooting/check-collections` (startExtCheckCollection): **not yet used**
- `GET /v1/troubleshooting/check-collections/{checkCollectionId}` (getExtCheckCollection): **not yet used**
- `PATCH /v1/troubleshooting/check-collections/{checkCollectionId}` (cancelExtCheckCollection): **not yet used**

## Checks

- `GET /v1/troubleshooting/checks` (listExtChecks): **not yet used**
- `POST /v1/troubleshooting/checks` (startExtCheck): **not yet used**
- `GET /v1/troubleshooting/checks/{checkId}` (getExtCheck): **not yet used**
- `PATCH /v1/troubleshooting/checks/{checkId}` (cancelExtCheck): **not yet used**

## DNS

- `GET /v1/dns/ptrs` (retrievePtrRecordsList): `ptr_record_data_source`
- `POST /v1/dns/ptrs` (createPtrRecord): `ptr_record_resource`
- `DELETE /v1/dns/ptrs/{ipAddress}` (deletePtrRecord): `ptr_record_resource`
- `GET /v1/dns/ptrs/{ipAddress}` (retrievePtrRecord): `ptr_record`
- `PUT /v1/dns/ptrs/{ipAddress}` (updatePtrRecord): `ptr_record_resource`
- `GET /v1/dns/zones` (retrieveDnsZonesList): `dns_zone_data_source`
- `POST /v1/dns/zones` (createDnsZone): `dns_zone_resource`
- `DELETE /v1/dns/zones/{zoneName}` (deleteDnsZone): `dns_zone_resource`
- `GET /v1/dns/zones/{zoneName}` (retrieveDnsZone): `dns_zone`
- `GET /v1/dns/zones/{zoneName}/records` (retrieveDnsZoneRecordsList): `dns_record`
- `POST /v1/dns/zones/{zoneName}/records` (createDnsZoneRecord): `dns_record`
- `DELETE /v1/dns/zones/{zoneName}/records/bulk` (bulkDeleteDnsZoneRecords): `dns_records_resource`
- `DELETE /v1/dns/zones/{zoneName}/records/{recordId}` (deleteDnsZoneRecord): `dns_record_resource`
- `PATCH /v1/dns/zones/{zoneName}/records/{recordId}` (updateDnsZoneRecord): `dns_record`

## DNS Audits

- `GET /v1/dns/records/audits` (retrieveRecordAuditsList): `area_audits`
- `GET /v1/dns/zones/audits` (retrieveDnsAuditsList): `area_audits`

## Domains

- `GET /v1/domains` (listDomains): **not yet used**
- `POST /v1/domains` (orderDomain): **not yet used**
- `GET /v1/domains/pending-actions` (listPendingActions): **not yet used**
- `GET /v1/domains/suggestions` (suggestDomains): **not yet used**
- `GET /v1/domains/tlds/contact-requirements` (listDomainTldContactRequirements): **not yet used**
- `GET /v1/domains/tlds/{tld}/contact-requirements` (getDomainTldContactRequirements): **not yet used**
- `GET /v1/domains/{domain}` (retrieveDomain): **not yet used**
- `PATCH /v1/domains/{domain}` (updateDomain): **not yet used**
- `POST /v1/domains/{domain}/cancel` (cancelDomain): **not yet used**
- `DELETE /v1/domains/{domain}/dns-sec` (removeDnsSecKeys): **not yet used**
- `PUT /v1/domains/{domain}/dns-sec` (setDnsSecKeys): **not yet used**
- `GET /v1/domains/{domain}/dns-sec/lookup` (lookupDnsSecKeys): **not yet used**
- `POST /v1/domains/{domain}/generate-auth-code` (getAuthCode): **not yet used**
- `POST /v1/domains/{domain}/revoke-cancellation` (revokeCancelDomain): **not yet used**
- `DELETE /v1/domains/{domain}/transfer-out` (revokeDomainTransferOut): **not yet used**
- `POST /v1/domains/{domain}/transfer-out` (confirmDomainTransferOut): **not yet used**
- `POST /v1/registries-domains/{domain}/check-availability` (validateDomainAvailability): **not yet used**

## Domains Audits

- `GET /v1/domains/audits` (retrieveDomainsAuditsList): `area_audits`

## Firewalls

- `GET /v1/firewalls` (retrieveFirewallList): `firewall_data_source`
- `POST /v1/firewalls` (createFirewall): `firewall_resource`
- `GET /v1/firewalls/preset-rules` (retrievePresetRules): `firewall_data_source`
- `DELETE /v1/firewalls/{firewallId}` (deleteFirewall): `firewall_resource`
- `GET /v1/firewalls/{firewallId}` (retrieveFirewall): `firewall`
- `PATCH /v1/firewalls/{firewallId}` (patchFirewall): `firewall_resource`
- `PUT /v1/firewalls/{firewallId}` (putFirewall): `firewall_resource`
- `DELETE /v1/firewalls/{firewallId}/instances/{instanceId}` (unassignInstanceFirewall): `firewall_assignment_resource`
- `POST /v1/firewalls/{firewallId}/instances/{instanceId}` (assignInstanceFirewall): `firewall_assignment_resource`

## Firewalls Audits

- `GET /v1/firewalls/audits` (retrieveFirewallAuditsList): `area_audits`

## Handles

- `GET /v1/domains/handles` (listHandles): **not yet used**
- `POST /v1/domains/handles` (createHandle): **not yet used**
- `DELETE /v1/domains/handles/{handleId}` (removeHandle): **not yet used**
- `GET /v1/domains/handles/{handleId}` (retrieveHandle): **not yet used**
- `PUT /v1/domains/handles/{handleId}` (updateHandle): **not yet used**
- `PATCH /v1/domains/handles/{handleId}/default` (setDefaultHandle): **not yet used**

## Handles Audits

- `GET /v1/domains/handles/audits` (retrieveHandlesAuditsList): `area_audits`

## Images

- `GET /v1/compute/images` (retrieveImageList): `image_data_source`
- `POST /v1/compute/images` (createCustomImage): `image_resource`
- `GET /v1/compute/images/stats` (retrieveCustomImagesStats): `image_stats_data_source`
- `DELETE /v1/compute/images/{imageId}` (deleteImage): `image_resource`
- `GET /v1/compute/images/{imageId}` (retrieveImage): `image`
- `PATCH /v1/compute/images/{imageId}` (updateImage): `image_resource`

## Images Audits

- `GET /v1/compute/images/audits` (retrieveImageAuditsList): `area_audits`

## Instance Actions

- `POST /v1/compute/instances/{instanceId}/actions/rescue` (rescue): `instance_command_resource`
- `POST /v1/compute/instances/{instanceId}/actions/resetPassword` (resetPasswordAction): `instance_command_resource`
- `POST /v1/compute/instances/{instanceId}/actions/restart` (restart): `instance_command_resource`
- `POST /v1/compute/instances/{instanceId}/actions/shutdown` (shutdown): `instance_resource`
- `POST /v1/compute/instances/{instanceId}/actions/start` (start): `instance_resource`
- `POST /v1/compute/instances/{instanceId}/actions/stop` (stop): `instance_resource`

## Instance Actions Audits

- `GET /v1/compute/instances/actions/audits` (retrieveInstancesActionsAuditsList): `area_audits`

## Instances

- `GET /v1/compute/instances` (retrieveInstancesList): `instance_data_source`
- `POST /v1/compute/instances` (createInstance): `instance_resource`
- `GET /v1/compute/instances/{instanceId}` (retrieveInstance): `instance`
- `PATCH /v1/compute/instances/{instanceId}` (patchInstance): `instance_resource`
- `PUT /v1/compute/instances/{instanceId}` (reinstallInstance): `instance_resource`
- `POST /v1/compute/instances/{instanceId}/cancel` (cancelInstance): `instance_resource`
- `GET /v1/compute/instances/{instanceId}/products/available` (retrieveAvailableInstanceProducts): `instance_products_data_source`
- `POST /v1/compute/instances/{instanceId}/regionChange` (requestRegionChange): `instance_command_resource`
- `GET /v1/compute/instances/{instanceId}/regionChange/check` (checkSetNewHost): `instance_data_source`
- `POST /v1/compute/instances/{instanceId}/upgrade` (upgradeInstance): `instance_resource`

## Instances Audits

- `GET /v1/compute/instances/audits` (retrieveInstancesAuditsList): `area_audits`

## Object Storages

- `GET /v1/data-centers` (retrieveDataCenterList): `data_center_data_source`
- `GET /v1/object-storages` (retrieveObjectStorageList): `object_storage_data_source`
- `POST /v1/object-storages` (createObjectStorage): `object_storage_resource`
- `GET /v1/object-storages/{objectStorageId}` (retrieveObjectStorage): `object_storage`
- `PATCH /v1/object-storages/{objectStorageId}` (updateObjectStorage): `object_storage_resource`
- `PATCH /v1/object-storages/{objectStorageId}/cancel` (CancelObjectStorage): `object_storage_resource`
- `POST /v1/object-storages/{objectStorageId}/resize` (upgradeObjectStorage): `object_storage_resource`
- `GET /v1/object-storages/{objectStorageId}/stats` (retrieveObjectStoragesStats): `object_storage_stats_data_source`

## Object Storages Audits

- `GET /v1/object-storages/audits` (retrieveObjectStorageAuditsList): `area_audits`

## Private Networks

- `GET /v1/private-networks` (retrievePrivateNetworkList): `private_network_data_source`
- `POST /v1/private-networks` (createPrivateNetwork): `private_network_resource`
- `DELETE /v1/private-networks/{privateNetworkId}` (deletePrivateNetwork): `private_network_resource`
- `GET /v1/private-networks/{privateNetworkId}` (retrievePrivateNetwork): `private_network`
- `PATCH /v1/private-networks/{privateNetworkId}` (patchPrivateNetwork): `private_network_resource`
- `DELETE /v1/private-networks/{privateNetworkId}/instances/{instanceId}` (unassignInstancePrivateNetwork): `private_network_assignment_resource`
- `POST /v1/private-networks/{privateNetworkId}/instances/{instanceId}` (assignInstancePrivateNetwork): `private_network_assignment_resource`

## Private Networks Audits

- `GET /v1/private-networks/audits` (retrievePrivateNetworkAuditsList): `area_audits`

## Remedies

- `GET /v1/troubleshooting/remedies` (listExtRemedies): **not yet used**
- `POST /v1/troubleshooting/remedies` (startExtRemedy): **not yet used**
- `GET /v1/troubleshooting/remedies/{remedyId}` (getExtRemedy): **not yet used**
- `PATCH /v1/troubleshooting/remedies/{remedyId}` (cancelExtRemedy): **not yet used**

## Roles

- `GET /v1/roles` (retrieveRoleList): **not yet used**
- `POST /v1/roles` (createRole): **not yet used**
- `GET /v1/roles/api-permissions` (retrieveApiPermissionsList): **not yet used**
- `DELETE /v1/roles/{roleId}` (deleteRole): **not yet used**
- `GET /v1/roles/{roleId}` (retrieveRole): **not yet used**
- `PUT /v1/roles/{roleId}` (updateRole): **not yet used**

## Roles Audits

- `GET /v1/roles/audits` (retrieveRoleAuditsList): `area_audits`

## Secrets

- `GET /v1/secrets` (retrieveSecretList): `secret_data_source`
- `POST /v1/secrets` (createSecret): `secret_resource`
- `DELETE /v1/secrets/{secretId}` (deleteSecret): `secret_resource`
- `GET /v1/secrets/{secretId}` (retrieveSecret): `secret`
- `PATCH /v1/secrets/{secretId}` (updateSecret): `secret_resource`

## Secrets Audits

- `GET /v1/secrets/audits` (retrieveSecretAuditsList): `area_audits`

## Snapshots

- `GET /v1/compute/instances/{instanceId}/snapshots` (retrieveSnapshotList): `snapshot_data_source`
- `POST /v1/compute/instances/{instanceId}/snapshots` (createSnapshot): `snapshot_resource`
- `DELETE /v1/compute/instances/{instanceId}/snapshots/{snapshotId}` (deleteSnapshot): `snapshot_resource`
- `GET /v1/compute/instances/{instanceId}/snapshots/{snapshotId}` (retrieveSnapshot): `snapshot`
- `PATCH /v1/compute/instances/{instanceId}/snapshots/{snapshotId}` (updateSnapshot): `snapshot_resource`
- `POST /v1/compute/instances/{instanceId}/snapshots/{snapshotId}/rollback` (rollbackSnapshot): `snapshot_rollback_resource`

## Snapshots Audits

- `GET /v1/compute/snapshots/audits` (retrieveSnapshotsAuditsList): `area_audits`

## Tag Assignments

- `GET /v1/tags/{tagId}/assignments` (retrieveAssignmentList): **not yet used**
- `DELETE /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` (deleteAssignment): **not yet used**
- `GET /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` (retrieveAssignment): **not yet used**
- `POST /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` (createAssignment): **not yet used**

## Tag Assignments Audits

- `GET /v1/tags/assignments/audits` (retrieveAssignmentsAuditsList): `area_audits`

## Tags

- `GET /v1/tags` (retrieveTagList): `tag_data_source`
- `POST /v1/tags` (createTag): `tag_resource`
- `DELETE /v1/tags/{tagId}` (deleteTag): `tag_resource`
- `GET /v1/tags/{tagId}` (retrieveTag): `tag`
- `PATCH /v1/tags/{tagId}` (updateTag): `tag_resource`

## Tags Audits

- `GET /v1/tags/audits` (retrieveTagAuditsList): `area_audits`

## User Accounts

- `PATCH /v1/me/account/{tenantId}/{customerId}` (makeDefaultAccount): **not yet used**
- `GET /v1/me/accounts` (listUserAccounts): **not yet used**
- `POST /v1/me/action/switchAccount` (switchAccount): **not yet used**

## Users

- `GET /v1/users` (retrieveUserList): **not yet used**
- `POST /v1/users` (createUser): **not yet used**
- `GET /v1/users/client` (retrieveUserClient): **not yet used**
- `PUT /v1/users/client/secret` (generateClientSecret): **not yet used**
- `GET /v1/users/is-password-set` (retrieveUserIsPasswordSet): **not yet used**
- `POST /v1/users/sso-token` (generateSsoToken): **not yet used**
- `DELETE /v1/users/{userId}` (deleteUser): **not yet used**
- `GET /v1/users/{userId}` (retrieveUser): **not yet used**
- `PATCH /v1/users/{userId}` (updateUser): **not yet used**
- `POST /v1/users/{userId}/mail-change-requests` (requestEmailChange): **not yet used**
- `POST /v1/users/{userId}/recovery-codes-reset-requests` (requestRecoveryCodesReset): **not yet used**
- `POST /v1/users/{userId}/resend-email-verification` (resendEmailVerification): **not yet used**
- `POST /v1/users/{userId}/reset-password` (resetPassword): **not yet used**

## Users Audits

- `GET /v1/users/audits` (retrieveUserAuditsList): `area_audits`

## Users Object Storage Credentials

- `GET /v1/users/{userId}/object-storages/credentials` (listObjectStorageCredentials): `object_storage_credential_data_source`
- `GET /v1/users/{userId}/object-storages/{objectStorageId}/credentials/{credentialId}` (getObjectStorageCredentials): `object_storage_credential`
- `PATCH /v1/users/{userId}/object-storages/{objectStorageId}/credentials/{credentialId}` (regenerateObjectStorageCredentials): `object_storage_credential_regeneration_resource`

## VIP

- `GET /v1/vips` (retrieveVipList): `vip_data_source`
- `GET /v1/vips/{ip}` (retrieveVip): `vip`
- `DELETE /v1/vips/{ip}/{resourceType}/{resourceId}` (unassignIp): `vip_assignment_resource`
- `POST /v1/vips/{ip}/{resourceType}/{resourceId}` (assignIp): `vip_assignment_resource`

## Vip Audits

- `GET /v1/vips/audits` (retrieveVipAuditsList): `area_audits`

100 of 163 operations are used.

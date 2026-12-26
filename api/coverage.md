# Which object calls which operation

Written by `make coverage` from Contabo's API description and the provider's source; do not edit.
Each operation is followed by the files in `internal/provider` that call it, which are named after the
resource (`_resource`), data source (`_data_source`) or ephemeral resource (`_ephemeral`) they hold.

## Check Collection Templates

- `GET /v1/troubleshooting/check-collection-templates` (listExtCheckCollectionTemplates): `troubleshooting_check_collection_template_data_source`
- `GET /v1/troubleshooting/check-collection-templates/{checkCollectionTemplateId}` (getExtCheckCollectionTemplate): `troubleshooting_check_collection_template_data_source`

## Check Collections

- `GET /v1/troubleshooting/check-collections` (listExtCheckCollections): `troubleshooting_check_collection_data_source`
- `POST /v1/troubleshooting/check-collections` (startExtCheckCollection): `troubleshooting_check_collection_resource`
- `GET /v1/troubleshooting/check-collections/{checkCollectionId}` (getExtCheckCollection): `troubleshooting_check_collection`
- `PATCH /v1/troubleshooting/check-collections/{checkCollectionId}` (cancelExtCheckCollection): `troubleshooting_check_collection_resource`

## Checks

- `GET /v1/troubleshooting/checks` (listExtChecks): `troubleshooting_check_data_source`
- `POST /v1/troubleshooting/checks` (startExtCheck): `troubleshooting_check_resource`
- `GET /v1/troubleshooting/checks/{checkId}` (getExtCheck): `troubleshooting_check`
- `PATCH /v1/troubleshooting/checks/{checkId}` (cancelExtCheck): `troubleshooting_check_resource`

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
- `DELETE /v1/dns/zones/{zoneName}/records/{recordId}` (deleteDnsZoneRecord): `dns_record_resource`, `dns_zone_resource`
- `PATCH /v1/dns/zones/{zoneName}/records/{recordId}` (updateDnsZoneRecord): `dns_record`

## DNS Audits

- `GET /v1/dns/records/audits` (retrieveRecordAuditsList): `area_audits`
- `GET /v1/dns/zones/audits` (retrieveDnsAuditsList): `area_audits`

## Domains

- `GET /v1/domains` (listDomains): `domain_data_source`
- `POST /v1/domains` (orderDomain): `domain_resource`
- `GET /v1/domains/pending-actions` (listPendingActions): `domain_questions_data_source`
- `GET /v1/domains/suggestions` (suggestDomains): `domain_questions_data_source`
- `GET /v1/domains/tlds/contact-requirements` (listDomainTldContactRequirements): `domain_tld_data_source`
- `GET /v1/domains/tlds/{tld}/contact-requirements` (getDomainTldContactRequirements): `domain_tld_data_source`
- `GET /v1/domains/{domain}` (retrieveDomain): `domain`
- `PATCH /v1/domains/{domain}` (updateDomain): `domain_resource`
- `POST /v1/domains/{domain}/cancel` (cancelDomain): `domain_resource`
- `DELETE /v1/domains/{domain}/dns-sec` (removeDnsSecKeys): `domain_dnssec_resource`
- `PUT /v1/domains/{domain}/dns-sec` (setDnsSecKeys): `domain_dnssec_resource`
- `GET /v1/domains/{domain}/dns-sec/lookup` (lookupDnsSecKeys): `domain_dnssec_keys_data_source`
- `POST /v1/domains/{domain}/generate-auth-code` (getAuthCode): `domain_auth_code_resource`
- `POST /v1/domains/{domain}/revoke-cancellation` (revokeCancelDomain): `domain_resource`
- `DELETE /v1/domains/{domain}/transfer-out` (revokeDomainTransferOut): `domain_transfer_out_resource`
- `POST /v1/domains/{domain}/transfer-out` (confirmDomainTransferOut): `domain_transfer_out_resource`
- `POST /v1/registries-domains/{domain}/check-availability` (validateDomainAvailability): `domain_questions_data_source`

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

- `GET /v1/domains/handles` (listHandles): `domain_handle_data_source`
- `POST /v1/domains/handles` (createHandle): `domain_handle_resource`
- `DELETE /v1/domains/handles/{handleId}` (removeHandle): `domain_handle_resource`
- `GET /v1/domains/handles/{handleId}` (retrieveHandle): `domain_handle`
- `PUT /v1/domains/handles/{handleId}` (updateHandle): `domain_handle_resource`
- `PATCH /v1/domains/handles/{handleId}/default` (setDefaultHandle): `domain_handle_resource`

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
- `PUT /v1/compute/instances/{instanceId}` (reinstallInstance): `instance_reinstall`
- `POST /v1/compute/instances/{instanceId}/cancel` (cancelInstance): `instance_resource`
- `GET /v1/compute/instances/{instanceId}/products/available` (retrieveAvailableInstanceProducts): `instance_products_data_source`
- `POST /v1/compute/instances/{instanceId}/regionChange` (requestRegionChange): `instance_command_resource`
- `GET /v1/compute/instances/{instanceId}/regionChange/check` (checkSetNewHost): `instance_data_source`
- `POST /v1/compute/instances/{instanceId}/upgrade` (upgradeInstance): `instance_order`

## Instances Audits

- `GET /v1/compute/instances/audits` (retrieveInstancesAuditsList): `area_audits`, `instance_order`, `instance_reinstall`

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

- `GET /v1/troubleshooting/remedies` (listExtRemedies): `troubleshooting_remedy_data_source`
- `POST /v1/troubleshooting/remedies` (startExtRemedy): `troubleshooting_remedy_resource`
- `GET /v1/troubleshooting/remedies/{remedyId}` (getExtRemedy): `troubleshooting_remedy`
- `PATCH /v1/troubleshooting/remedies/{remedyId}` (cancelExtRemedy): `troubleshooting_remedy_resource`

## Roles

- `GET /v1/roles` (retrieveRoleList): `role_data_source`
- `POST /v1/roles` (createRole): `role_resource`
- `GET /v1/roles/api-permissions` (retrieveApiPermissionsList): `api_permission_data_source`
- `DELETE /v1/roles/{roleId}` (deleteRole): `role_resource`
- `GET /v1/roles/{roleId}` (retrieveRole): `role`
- `PUT /v1/roles/{roleId}` (updateRole): `role_resource`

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

- `GET /v1/tags/{tagId}/assignments` (retrieveAssignmentList): `tag_assignment_data_source`
- `DELETE /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` (deleteAssignment): `tag_assignment_resource`
- `GET /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` (retrieveAssignment): `tag_assignment`
- `POST /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` (createAssignment): `tag_assignment_resource`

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

- `PATCH /v1/me/account/{tenantId}/{customerId}` (makeDefaultAccount): `account_default_resource`
- `GET /v1/me/accounts` (listUserAccounts): `account`
- `POST /v1/me/action/switchAccount` (switchAccount): `account_token_ephemeral`

## Users

- `GET /v1/users` (retrieveUserList): `user_data_source`
- `POST /v1/users` (createUser): `user_resource`
- `GET /v1/users/client` (retrieveUserClient): `user_client_data_source`
- `PUT /v1/users/client/secret` (generateClientSecret): `user_client_secret_resource`
- `GET /v1/users/is-password-set` (retrieveUserIsPasswordSet): `user_is_password_set_data_source`
- `POST /v1/users/sso-token` (generateSsoToken): `user_sso_token_ephemeral`
- `DELETE /v1/users/{userId}` (deleteUser): `user_resource`
- `GET /v1/users/{userId}` (retrieveUser): `user`
- `PATCH /v1/users/{userId}` (updateUser): `user_resource`
- `POST /v1/users/{userId}/mail-change-requests` (requestEmailChange): `user_command_resource`
- `POST /v1/users/{userId}/recovery-codes-reset-requests` (requestRecoveryCodesReset): `user_command_resource`
- `POST /v1/users/{userId}/resend-email-verification` (resendEmailVerification): `user_command_resource`
- `POST /v1/users/{userId}/reset-password` (resetPassword): `user_command_resource`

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

163 of 163 operations are used.

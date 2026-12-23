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

- `GET /v1/dns/ptrs` (retrievePtrRecordsList): **not yet used**
- `POST /v1/dns/ptrs` (createPtrRecord): **not yet used**
- `DELETE /v1/dns/ptrs/{ipAddress}` (deletePtrRecord): **not yet used**
- `GET /v1/dns/ptrs/{ipAddress}` (retrievePtrRecord): **not yet used**
- `PUT /v1/dns/ptrs/{ipAddress}` (updatePtrRecord): **not yet used**
- `GET /v1/dns/zones` (retrieveDnsZonesList): **not yet used**
- `POST /v1/dns/zones` (createDnsZone): **not yet used**
- `DELETE /v1/dns/zones/{zoneName}` (deleteDnsZone): **not yet used**
- `GET /v1/dns/zones/{zoneName}` (retrieveDnsZone): **not yet used**
- `GET /v1/dns/zones/{zoneName}/records` (retrieveDnsZoneRecordsList): **not yet used**
- `POST /v1/dns/zones/{zoneName}/records` (createDnsZoneRecord): **not yet used**
- `DELETE /v1/dns/zones/{zoneName}/records/bulk` (bulkDeleteDnsZoneRecords): **not yet used**
- `DELETE /v1/dns/zones/{zoneName}/records/{recordId}` (deleteDnsZoneRecord): **not yet used**
- `PATCH /v1/dns/zones/{zoneName}/records/{recordId}` (updateDnsZoneRecord): **not yet used**

## DNS Audits

- `GET /v1/dns/records/audits` (retrieveRecordAuditsList): **not yet used**
- `GET /v1/dns/zones/audits` (retrieveDnsAuditsList): **not yet used**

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

- `GET /v1/domains/audits` (retrieveDomainsAuditsList): **not yet used**

## Firewalls

- `GET /v1/firewalls` (retrieveFirewallList): **not yet used**
- `POST /v1/firewalls` (createFirewall): **not yet used**
- `GET /v1/firewalls/preset-rules` (retrievePresetRules): **not yet used**
- `DELETE /v1/firewalls/{firewallId}` (deleteFirewall): **not yet used**
- `GET /v1/firewalls/{firewallId}` (retrieveFirewall): **not yet used**
- `PATCH /v1/firewalls/{firewallId}` (patchFirewall): **not yet used**
- `PUT /v1/firewalls/{firewallId}` (putFirewall): **not yet used**
- `DELETE /v1/firewalls/{firewallId}/instances/{instanceId}` (unassignInstanceFirewall): **not yet used**
- `POST /v1/firewalls/{firewallId}/instances/{instanceId}` (assignInstanceFirewall): **not yet used**

## Firewalls Audits

- `GET /v1/firewalls/audits` (retrieveFirewallAuditsList): **not yet used**

## Handles

- `GET /v1/domains/handles` (listHandles): **not yet used**
- `POST /v1/domains/handles` (createHandle): **not yet used**
- `DELETE /v1/domains/handles/{handleId}` (removeHandle): **not yet used**
- `GET /v1/domains/handles/{handleId}` (retrieveHandle): **not yet used**
- `PUT /v1/domains/handles/{handleId}` (updateHandle): **not yet used**
- `PATCH /v1/domains/handles/{handleId}/default` (setDefaultHandle): **not yet used**

## Handles Audits

- `GET /v1/domains/handles/audits` (retrieveHandlesAuditsList): **not yet used**

## Images

- `GET /v1/compute/images` (retrieveImageList): **not yet used**
- `POST /v1/compute/images` (createCustomImage): **not yet used**
- `GET /v1/compute/images/stats` (retrieveCustomImagesStats): **not yet used**
- `DELETE /v1/compute/images/{imageId}` (deleteImage): **not yet used**
- `GET /v1/compute/images/{imageId}` (retrieveImage): **not yet used**
- `PATCH /v1/compute/images/{imageId}` (updateImage): **not yet used**

## Images Audits

- `GET /v1/compute/images/audits` (retrieveImageAuditsList): **not yet used**

## Instance Actions

- `POST /v1/compute/instances/{instanceId}/actions/rescue` (rescue): **not yet used**
- `POST /v1/compute/instances/{instanceId}/actions/resetPassword` (resetPasswordAction): **not yet used**
- `POST /v1/compute/instances/{instanceId}/actions/restart` (restart): **not yet used**
- `POST /v1/compute/instances/{instanceId}/actions/shutdown` (shutdown): **not yet used**
- `POST /v1/compute/instances/{instanceId}/actions/start` (start): **not yet used**
- `POST /v1/compute/instances/{instanceId}/actions/stop` (stop): **not yet used**

## Instance Actions Audits

- `GET /v1/compute/instances/actions/audits` (retrieveInstancesActionsAuditsList): **not yet used**

## Instances

- `GET /v1/compute/instances` (retrieveInstancesList): **not yet used**
- `POST /v1/compute/instances` (createInstance): **not yet used**
- `GET /v1/compute/instances/{instanceId}` (retrieveInstance): **not yet used**
- `PATCH /v1/compute/instances/{instanceId}` (patchInstance): **not yet used**
- `PUT /v1/compute/instances/{instanceId}` (reinstallInstance): **not yet used**
- `POST /v1/compute/instances/{instanceId}/cancel` (cancelInstance): **not yet used**
- `GET /v1/compute/instances/{instanceId}/products/available` (retrieveAvailableInstanceProducts): **not yet used**
- `POST /v1/compute/instances/{instanceId}/regionChange` (requestRegionChange): **not yet used**
- `GET /v1/compute/instances/{instanceId}/regionChange/check` (checkSetNewHost): **not yet used**
- `POST /v1/compute/instances/{instanceId}/upgrade` (upgradeInstance): **not yet used**

## Instances Audits

- `GET /v1/compute/instances/audits` (retrieveInstancesAuditsList): **not yet used**

## Object Storages

- `GET /v1/data-centers` (retrieveDataCenterList): **not yet used**
- `GET /v1/object-storages` (retrieveObjectStorageList): **not yet used**
- `POST /v1/object-storages` (createObjectStorage): **not yet used**
- `GET /v1/object-storages/{objectStorageId}` (retrieveObjectStorage): **not yet used**
- `PATCH /v1/object-storages/{objectStorageId}` (updateObjectStorage): **not yet used**
- `PATCH /v1/object-storages/{objectStorageId}/cancel` (CancelObjectStorage): **not yet used**
- `POST /v1/object-storages/{objectStorageId}/resize` (upgradeObjectStorage): **not yet used**
- `GET /v1/object-storages/{objectStorageId}/stats` (retrieveObjectStoragesStats): **not yet used**

## Object Storages Audits

- `GET /v1/object-storages/audits` (retrieveObjectStorageAuditsList): **not yet used**

## Private Networks

- `GET /v1/private-networks` (retrievePrivateNetworkList): **not yet used**
- `POST /v1/private-networks` (createPrivateNetwork): **not yet used**
- `DELETE /v1/private-networks/{privateNetworkId}` (deletePrivateNetwork): **not yet used**
- `GET /v1/private-networks/{privateNetworkId}` (retrievePrivateNetwork): **not yet used**
- `PATCH /v1/private-networks/{privateNetworkId}` (patchPrivateNetwork): **not yet used**
- `DELETE /v1/private-networks/{privateNetworkId}/instances/{instanceId}` (unassignInstancePrivateNetwork): **not yet used**
- `POST /v1/private-networks/{privateNetworkId}/instances/{instanceId}` (assignInstancePrivateNetwork): **not yet used**

## Private Networks Audits

- `GET /v1/private-networks/audits` (retrievePrivateNetworkAuditsList): **not yet used**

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

- `GET /v1/roles/audits` (retrieveRoleAuditsList): **not yet used**

## Secrets

- `GET /v1/secrets` (retrieveSecretList): **not yet used**
- `POST /v1/secrets` (createSecret): **not yet used**
- `DELETE /v1/secrets/{secretId}` (deleteSecret): **not yet used**
- `GET /v1/secrets/{secretId}` (retrieveSecret): **not yet used**
- `PATCH /v1/secrets/{secretId}` (updateSecret): **not yet used**

## Secrets Audits

- `GET /v1/secrets/audits` (retrieveSecretAuditsList): **not yet used**

## Snapshots

- `GET /v1/compute/instances/{instanceId}/snapshots` (retrieveSnapshotList): **not yet used**
- `POST /v1/compute/instances/{instanceId}/snapshots` (createSnapshot): **not yet used**
- `DELETE /v1/compute/instances/{instanceId}/snapshots/{snapshotId}` (deleteSnapshot): **not yet used**
- `GET /v1/compute/instances/{instanceId}/snapshots/{snapshotId}` (retrieveSnapshot): **not yet used**
- `PATCH /v1/compute/instances/{instanceId}/snapshots/{snapshotId}` (updateSnapshot): **not yet used**
- `POST /v1/compute/instances/{instanceId}/snapshots/{snapshotId}/rollback` (rollbackSnapshot): **not yet used**

## Snapshots Audits

- `GET /v1/compute/snapshots/audits` (retrieveSnapshotsAuditsList): **not yet used**

## Tag Assignments

- `GET /v1/tags/{tagId}/assignments` (retrieveAssignmentList): **not yet used**
- `DELETE /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` (deleteAssignment): **not yet used**
- `GET /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` (retrieveAssignment): **not yet used**
- `POST /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` (createAssignment): **not yet used**

## Tag Assignments Audits

- `GET /v1/tags/assignments/audits` (retrieveAssignmentsAuditsList): **not yet used**

## Tags

- `GET /v1/tags` (retrieveTagList): `tag_data_source`
- `POST /v1/tags` (createTag): `tag_resource`
- `DELETE /v1/tags/{tagId}` (deleteTag): `tag_resource`
- `GET /v1/tags/{tagId}` (retrieveTag): `tag`
- `PATCH /v1/tags/{tagId}` (updateTag): `tag_resource`

## Tags Audits

- `GET /v1/tags/audits` (retrieveTagAuditsList): **not yet used**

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

- `GET /v1/users/audits` (retrieveUserAuditsList): **not yet used**

## Users Object Storage Credentials

- `GET /v1/users/{userId}/object-storages/credentials` (listObjectStorageCredentials): **not yet used**
- `GET /v1/users/{userId}/object-storages/{objectStorageId}/credentials/{credentialId}` (getObjectStorageCredentials): **not yet used**
- `PATCH /v1/users/{userId}/object-storages/{objectStorageId}/credentials/{credentialId}` (regenerateObjectStorageCredentials): **not yet used**

## VIP

- `GET /v1/vips` (retrieveVipList): **not yet used**
- `GET /v1/vips/{ip}` (retrieveVip): **not yet used**
- `DELETE /v1/vips/{ip}/{resourceType}/{resourceId}` (unassignIp): **not yet used**
- `POST /v1/vips/{ip}/{resourceType}/{resourceId}` (assignIp): **not yet used**

## Vip Audits

- `GET /v1/vips/audits` (retrieveVipAuditsList): **not yet used**

5 of 163 operations are used.

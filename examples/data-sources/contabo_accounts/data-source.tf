data "contabo_accounts" "all" {}

output "customers" {
  value = [for account in data.contabo_accounts.all.accounts : "${account.tenant_id}/${account.customer_id}"]
}

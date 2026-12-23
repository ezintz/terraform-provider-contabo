data "contabo_user_client" "this" {}

output "client_id" {
  value = data.contabo_user_client.this.client_id
}

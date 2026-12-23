# Everything that logs in with the old client secret stops working, this
# provider included. Change the date to replace the secret again.
resource "contabo_user_client_secret" "rotation" {
  triggers = {
    date = "2026-12-01"
  }
}

# Read it with: tofu output -raw client_secret
output "client_secret" {
  value     = contabo_user_client_secret.rotation.secret
  sensitive = true
}

resource "contabo_domain_auth_code" "move" {
  domain = "example.com"

  # Change the value to ask for a code again.
  triggers = {
    run = "1"
  }
}

output "auth_code" {
  value     = contabo_domain_auth_code.move.auth_code
  sensitive = true
}

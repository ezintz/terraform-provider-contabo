data "contabo_users" "company" {
  email   = "@example.com"
  enabled = true
}

output "without_second_factor" {
  value = [for user in data.contabo_users.company.users : user.email if !user.totp && !user.secondary_email]
}

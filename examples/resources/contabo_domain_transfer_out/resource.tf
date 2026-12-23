# Refuses another registrar's request. "confirm" would give the domain away.
resource "contabo_domain_transfer_out" "refuse" {
  domain = "example.com"
  action = "revoke"

  # Change the value to answer a later request.
  triggers = {
    request = "2027-01-15"
  }
}

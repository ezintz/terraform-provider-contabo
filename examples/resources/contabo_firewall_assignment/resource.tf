# Puts two servers, named by their numbers, behind the same firewall.
resource "contabo_firewall_assignment" "web" {
  for_each = toset(["100001", "100002"])

  firewall_id = contabo_firewall.web.id
  instance_id = each.value
}

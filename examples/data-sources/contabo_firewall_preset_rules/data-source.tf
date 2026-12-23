data "contabo_firewall_preset_rules" "all" {}

# A firewall made of two of Contabo's ready-made sets.
resource "contabo_firewall" "web" {
  name = "web"
  rules = {
    inbound = concat(
      data.contabo_firewall_preset_rules.all.preset_rules["SSH"].inbound,
      data.contabo_firewall_preset_rules.all.preset_rules["HTTPS"].inbound,
    )
  }
}

# Applying this orders the domain, which costs money and cannot be undone.
resource "contabo_domain" "main" {
  domain = "example.com"

  handles = {
    owner = contabo_domain_handle.owner.id
    admin = contabo_domain_handle.owner.id
    tech  = contabo_domain_handle.owner.id
    zone  = contabo_domain_handle.owner.id
  }

  nameservers = [
    { hostname = "ns1.contabo.net" },
    { hostname = "ns2.contabo.net" },
    { hostname = "ns3.contabo.net" },
  ]

  # Keeps a mistaken destroy from cancelling the domain.
  lifecycle {
    prevent_destroy = true
  }
}

variable "auth_code" {
  type      = string
  sensitive = true
  ephemeral = true
}

# Moves a domain here from another registrar.
resource "contabo_domain" "moved" {
  domain       = "example.net"
  auth_code_wo = var.auth_code
  handles      = contabo_domain.main.handles
  nameservers  = contabo_domain.main.nameservers
}

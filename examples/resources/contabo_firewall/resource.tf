resource "contabo_firewall" "web" {
  name        = "web"
  description = "HTTP for everyone, SSH from the office"

  rules = {
    inbound = [
      {
        protocol     = "tcp"
        dest_ports   = ["80", "443"]
        src_cidr     = { ipv4 = ["AnyIPv4"], ipv6 = ["AnyIPv6"] }
        display_name = "HTTP and HTTPS"
      },
      {
        protocol     = "tcp"
        dest_ports   = ["22"]
        src_cidr     = { ipv4 = ["203.0.113.7/32"] }
        display_name = "SSH from the office"
      },
    ]
  }
}

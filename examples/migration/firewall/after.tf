resource "contabo_firewall" "web" {
  name         = "web"
  description  = "HTTP for everyone, SSH from the office"
  status       = "active"
  instance_ids = [contabo_instance.web.id]

  rules {
    inbound {
      protocol   = "tcp"
      action     = "accept"
      status     = "active"
      dest_ports = ["80", "443"]
      src_cidr {
        ipv4 = ["0.0.0.0/0"]
        ipv6 = ["::/0"]
      }
    }
    inbound {
      protocol   = "tcp"
      action     = "accept"
      status     = "active"
      dest_ports = ["22"]
      src_cidr {
        ipv4 = ["203.0.113.7"]
      }
    }
    inbound {
      protocol = "any"
      action   = "accept"
      status   = "active"
      src_cidr {
        ipv4 = ["198.51.100.0/24"]
      }
    }
  }
}

import {
  to = contabo_firewall.web
  id = "b943b25a-c8b5-4570-9135-4bbaa7615b81"
}

import {
  to = contabo_firewall_assignment.web
  id = "b943b25a-c8b5-4570-9135-4bbaa7615b81/100001" # <firewall id>/<instance id>
}

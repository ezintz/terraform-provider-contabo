resource "contabo_dns_records" "mail" {
  zone_name = "example.com"

  records = {
    host  = { name = "mail", type = "A", data = "192.0.2.10" }
    mx    = { type = "MX", prio = 10, data = "mail.example.com" }
    spf   = { type = "TXT", data = "v=spf1 mx -all" }
    dmarc = { name = "_dmarc", type = "TXT", data = "v=DMARC1; p=reject" }
    imaps = { name = "_imaps._tcp", type = "SRV", prio = 0, weight = 1, port = 993, data = "mail.example.com" }
    caa   = { type = "CAA", flag = 0, tag = "issue", data = "letsencrypt.org" }
  }
}

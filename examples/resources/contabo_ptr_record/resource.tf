resource "contabo_ptr_record" "mail" {
  ip  = "192.0.2.10"
  ptr = "mail.example.com"
}

resource "contabo_ptr_record" "mail_ipv6" {
  ip  = "2001:db8::10"
  ptr = "mail.example.com"
  ttl = 3600
}

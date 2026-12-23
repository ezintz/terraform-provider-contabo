data "contabo_check" "ping" {
  id = 12345
}

output "ping_result" {
  value = "${data.contabo_check.ping.status}: ${data.contabo_check.ping.note}"
}

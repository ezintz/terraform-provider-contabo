data "contabo_remedies" "server" {
  object_id = "23456"
}

output "remedies" {
  value = { for remedy in data.contabo_remedies.server.remedies : remedy.id => remedy.name }
}

data "contabo_domain_pending_actions" "all" {}

output "waiting_for_an_answer" {
  value = data.contabo_domain_pending_actions.all.domain_pending_actions[*].domain
}

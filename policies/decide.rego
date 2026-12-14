package beaver.decide

import rego.v1

default backend := "local"
default allow_egress := false
default token_cap := 4096
default reversible_redact := false

# Cloud is allowed only for non-confidential/non-secret, source-authorized,
# non-realtime, non-agent requests that still have budget.
backend := "cloud" if {
	input.data_level != "confidential"
	input.data_level != "secret"
	input.egress_allowed_by_source == true
	input.latency_sla != "realtime"
	input.task_type != "agent"
	input.budget_left > 0
}

allow_egress if {
	backend == "cloud"
}

redact_fields := ["idcard", "phone", "bank_account", "email"] if {
	input.data_level == "confidential"
}

redact_fields := ["idcard", "phone", "bank_account", "email", "address"] if {
	input.data_level == "secret"
}

model := "qwen3:7b" if {
	backend == "local"
	input.task_type == "chat"
}

model := "qwen3:14b" if {
	backend == "local"
	input.task_type != "chat"
}

model := "gpt-4o-mini" if {
	backend == "cloud"
}

reason := r if {
	allow_egress
	r := sprintf("allowed -> cloud model=%s", [model])
} else := r if {
	r := sprintf("data_level=%s -> local only", [input.data_level])
}

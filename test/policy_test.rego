package beaver.decide_test

import rego.v1

import data.beaver.decide

# Case 1: internal + egress allowed + budget -> cloud.
test_cloud_allowed if {
	decide.backend == "cloud" with input as {
		"data_level": "internal", "task_type": "chat",
		"latency_sla": "interactive", "budget_left": 10,
		"egress_allowed_by_source": true,
	}
	decide.allow_egress with input as {
		"data_level": "internal", "task_type": "chat",
		"latency_sla": "interactive", "budget_left": 10,
		"egress_allowed_by_source": true,
	}
}

# Case 2: confidential -> local, redact includes idcard.
test_confidential_local if {
	decide.backend == "local" with input as {"data_level": "confidential", "egress_allowed_by_source": true, "task_type": "summarize", "latency_sla": "interactive", "budget_left": 10}
	"idcard" in decide.redact_fields with input as {"data_level": "confidential"}
}

# Case 3: secret -> local, redact includes address.
test_secret_local if {
	decide.backend == "local" with input as {"data_level": "secret", "egress_allowed_by_source": true, "task_type": "chat", "latency_sla": "interactive", "budget_left": 10}
	"address" in decide.redact_fields with input as {"data_level": "secret"}
}

# Case 4: agent never goes cloud.
test_agent_local if {
	decide.backend == "local" with input as {"data_level": "internal", "task_type": "agent", "latency_sla": "interactive", "budget_left": 10, "egress_allowed_by_source": true}
}

# Realtime never goes cloud.
test_realtime_local if {
	decide.backend == "local" with input as {"data_level": "internal", "task_type": "chat", "latency_sla": "realtime", "budget_left": 10, "egress_allowed_by_source": true}
}

# No budget -> local.
test_no_budget_local if {
	decide.backend == "local" with input as {"data_level": "internal", "task_type": "chat", "latency_sla": "interactive", "budget_left": 0, "egress_allowed_by_source": true}
}

# No source egress authorization -> local.
test_no_egress_auth_local if {
	decide.backend == "local" with input as {"data_level": "internal", "task_type": "chat", "latency_sla": "interactive", "budget_left": 10, "egress_allowed_by_source": false}
}

# Cloud model is gpt-4o-mini; local chat is qwen3:7b.
test_models if {
	decide.model == "gpt-4o-mini" with input as {"data_level": "internal", "task_type": "chat", "latency_sla": "interactive", "budget_left": 10, "egress_allowed_by_source": true}
	decide.model == "qwen3:7b" with input as {"data_level": "internal", "task_type": "chat", "latency_sla": "realtime", "budget_left": 10, "egress_allowed_by_source": true}
}

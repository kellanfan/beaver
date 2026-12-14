"""
Beaver LiteLLM connector.

Register in litellm_config.yaml:

    callbacks:
      - connectors.litellm_callback.policy_logger

The connector is a sidecar decision consumer: it asks Beaver where a request
should go, applies the answer to LiteLLM kwargs, and — if Beaver is down — lets
the original request through unchanged (bypass semantics). It never touches
prompt content and never logs sensitive fields.
"""

import os

import httpx
from litellm.integrations.custom_logger import CustomLogger

BEAVER_URL = os.environ.get("BEAVER_URL", "http://beaver:8080/v1/decide")
BEAVER_LOCAL_API_BASE = os.environ.get(
    "BEAVER_LOCAL_API_BASE", "http://vllm-local:8000/v1"
)


class BeaverPolicyLogger(CustomLogger):
    """Calls Beaver's /v1/decide in log_pre_api_call and applies the verdict."""

    def log_pre_api_call(self, model, messages, kwargs):
        try:
            litellm_params = kwargs.get("litellm_params", {})
            metadata = litellm_params.get("metadata", {}) or {}

            payload = {
                "subject": {
                    "user_id": metadata.get("user_id", ""),
                    "dept": metadata.get("dept", ""),
                    "role": metadata.get("role", ""),
                },
                "task_type": metadata.get("task_type", "chat"),
                "data_level": metadata.get("data_level", "internal"),
                "latency_sla": metadata.get("latency_sla", "interactive"),
                "egress_allowed_by_source": bool(metadata.get("egress_ok", False)),
                "budget_left": float(metadata.get("budget_left", 0.0)),
            }

            resp = httpx.post(BEAVER_URL, json=payload, timeout=2.0)
            resp.raise_for_status()
            d = resp.json()

            kwargs["model"] = d["model"]
            if d.get("backend") == "local":
                kwargs["api_base"] = BEAVER_LOCAL_API_BASE
            if "max_tokens" in kwargs and "token_cap" in d:
                kwargs["max_tokens"] = min(kwargs["max_tokens"], d["token_cap"])
            metadata["_beaver"] = d

            # Only decision_id and reason are ever logged.
            print(
                "[beaver] decision_id=%s reason=%s"
                % (d.get("decision_id", ""), d.get("reason", ""))
            )
        except Exception as exc:  # noqa: BLE001 - bypass semantics: never block
            print("[beaver] bypass (beaver unavailable): %s" % type(exc).__name__)


# Alias used by the sample litellm_config.yaml.
policy_logger = BeaverPolicyLogger()

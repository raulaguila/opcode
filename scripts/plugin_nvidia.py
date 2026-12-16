"""Opt-in NVIDIA API settings for temporary MCP exercises only."""
import json
import os
from pathlib import Path
import re

ENDPOINT = "https://integrate.api.nvidia.com/v1"
KEY_ENV = "NVIDIA_API_KEY"


def credential(profile=None):
    if profile:
        path = Path.home() / ".opcode/config.json"
        entry = json.loads(path.read_text())["providerProfiles"][profile]
        if (entry.get("baseURL") != ENDPOINT or entry.get("tlsInsecure") or entry.get("disabled")
                or entry.get("apiKeyRef") or entry.get("apiKeyEnv") not in (None, "", KEY_ENV)):
            raise ValueError("Expected an enabled NVIDIA HTTPS profile with a literal key or NVIDIA_API_KEY")
        if not entry.get("apiKeyEnv") and entry.get("apiKey"):
            return entry["apiKey"]
    key = os.environ.get(KEY_ENV)
    if not key:
        raise ValueError("NVIDIA_API_KEY is required for NVIDIA evaluation")
    return key


def agent_config(model):
    if not re.fullmatch(r"nvidia/nemotron[a-z0-9._-]{1,100}", model):
        raise ValueError("Use a Nemotron model ID from the NVIDIA API catalog")
    return dict(
        providerProfiles={"nvidia": dict(backend="openai", api="chat_completions", baseURL=ENDPOINT,
                                         apiKeyEnv=KEY_ENV)},
        models={"nvidia.coder": dict(provider="openai", provider_profile="nvidia", api="chat_completions",
                                     api_model=model, context_window=16384, default_max_tokens=4096)},
        agents={"coder": {"model": "nvidia.coder"}})

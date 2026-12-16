from pathlib import Path

import anthropic

PROMPT = Path("prompts/classify.txt").read_text()
LABELS = {"billing", "shipping", "other"}
client = anthropic.Anthropic()


def classify(ticket_id: str, body: str) -> dict:
    reply = client.messages.create(
        model="claude-sonnet-4-5",
        max_tokens=64,
        system=PROMPT,
        messages=[{"role": "user", "content": f"{ticket_id}\n{body}"}],
    )
    text = reply.content[0].text.strip().strip("`").lower()
    label = text if text in LABELS else "other"
    return {"id": ticket_id, "label": label}


TOOLS = [
    {
        "name": "refund",
        "description": "Refund an order. reason must be one of damaged, late or duplicate.",
        "input_schema": {
            "type": "object",
            "properties": {"order_id": {"type": "string"}, "reason": {"type": "string"}},
        },
    }
]

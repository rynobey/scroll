# Mermaid diagram sample

scroll renders `mermaid` code blocks via
[`termaid`](https://github.com/fasouto/termaid) when it's on
PATH. Without termaid, the block falls back to
syntax-highlighted source.

```bash
# One-time install (Python — termaid is on PyPI, not in Go's index):
pip install termaid
```

Termaid renders mermaid as Unicode box-drawing text, so labels
stay legible at any terminal size and there's no Chromium /
PNG round-trip.

## Flowchart

```mermaid
flowchart LR
    A[Start] --> B{Is it fine?}
    B -->|yes| C[Ship it]
    B -->|no| D[Fix it]
    D --> B
    C --> E[Done]
```

## Sequence

```mermaid
sequenceDiagram
    participant U as User
    participant S as scroll
    participant T as termaid
    U->>S: open mermaid.md
    S->>T: render diagram
    T-->>S: text lines
    S-->>U: inline diagram
```

## State machine

```mermaid
stateDiagram-v2
    [*] --> Idle
    Idle --> Loading: fetch
    Loading --> Ready: success
    Loading --> Error: fail
    Error --> Idle: retry
    Ready --> [*]
```

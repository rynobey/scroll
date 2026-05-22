# Mermaid diagram sample

scroll renders `mermaid` code blocks as diagrams when
[`mmdc`](https://github.com/mermaid-js/mermaid-cli) is on PATH.
Without mmdc, the block falls back to syntax-highlighted source.

```bash
# One-time install (npm global):
npm install -g @mermaid-js/mermaid-cli

# Or via apt on some distros:
sudo apt install mermaid-cli
```

Rendered PNGs are cached at `~/.cache/scroll/mermaid/` keyed by
content hash, so edits cause a re-render but unchanged diagrams
reload instantly.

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
    participant M as mmdc
    U->>S: open mermaid.md
    S->>M: render diagram
    M-->>S: diagram.png
    S-->>U: inline image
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

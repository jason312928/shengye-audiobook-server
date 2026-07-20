"""Local ML model servers for the Audiobook Go controller.

The Go controller calls these HTTP endpoints to perform GPU/CPU bound
inference. The servers hold exactly one model in memory at a time and
evict it on demand. They are stateless w.r.t. the Go controller —
segment queueing, claim/report and lifecycle are all handled in Go.
"""

__version__ = "0.1.0"

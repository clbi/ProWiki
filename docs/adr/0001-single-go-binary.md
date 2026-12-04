# 0001: Single Go binary with embedded React frontend

Status: accepted (2026-12-04)

## Context
ProWiki should run in a slim container and be easy to operate. The UI must
feel modern (drag-and-drop kanban, timelines, rich text editing).

## Decision
- Backend in Go, one binary, standard library `net/http` routing.
- Frontend in React + TypeScript built with Vite, embedded with `go:embed`
  and served by the same binary.
- UI libraries: Tailwind CSS with shadcn/ui components, TanStack Query and
  TanStack Router, dnd-kit for drag-and-drop, TipTap (ProseMirror) for rich
  text. Timelines and the annual wheel are custom components (SVG).
- Container: multi-stage build, static binary (`CGO_ENABLED=0`) in
  `gcr.io/distroless/static` running as non-root. Target image size under
  50 MB.
- English only UI, but strings kept in one place so i18n stays possible.

## Consequences
- One artifact to deploy and version; frontend and API cannot drift.
- Frontend build (Node) is needed at build time only, not at runtime.
- Development uses Vite dev server with a proxy to the Go API.

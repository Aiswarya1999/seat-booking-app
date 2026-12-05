# DECISIONS

## How I used AI
- Used Claude for planning, boilerplate (Dockerfiles, compose) and edge-case brainstorming.
- **Mistake the AI made and I fixed:** the generated Dockerfile used a Go image
  (golang:1.24) that did not match my local Go version in go.mod. The build then failed a second time because the pgx library needed Go 1.25. I fixed it by aligning go.mod and the Dockerfile image to Go 1.25.

## Assumptions and questions
(to fill in)

## Database schema
(to fill in)

## Edge cases and how each is handled
(to fill in)

## Incomplete / known issues / with more time
(to fill in)
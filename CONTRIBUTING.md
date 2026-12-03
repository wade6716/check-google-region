# Contributing to check-google-region

Thank you for considering contributing to `check-google-region`!

## Development Setup

This project is written in **Go** with **zero third-party runtime dependencies** (Go standard library only).

1. Fork and clone the repository:
   ```bash
   git clone https://github.com/wade6716/check-google-region.git
   cd check-google-region
   ```

2. Run locally with Go:
   ```bash
   go run ./cmd/check-google-region --check
   ```

3. Run the unit test suite:
   ```bash
   go test -v ./...
   ```

## Pull Request Guidelines

- Ensure `go vet ./...` and all tests pass (`go test -v ./...`).
- Keep runtime dependencies at **zero** (Go standard library only).
- Keep cross-platform compatibility intact (Windows, Linux, macOS).
- Update the documentation (`README.md` and `README_EN.md`) if introducing new flags or configurations.

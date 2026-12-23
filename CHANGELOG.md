# Changelog

## [0.1.8](https://github.com/j0sh3rs/external-dns-controld-webhook/compare/v0.1.7...v0.1.8) (2026-12-23)


### Bug Fixes

* **deps:** update sigs.k8s.io/external-dns digest to 99ae4bf ([#66](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/66)) ([76759cb](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/76759cbeacaa952510f903c036eaf27d78f8368a))

## [0.1.7](https://github.com/j0sh3rs/external-dns-controld-webhook/compare/v0.1.6...v0.1.7) (2026-12-22)


### Bug Fixes

* **provider:** reject null endpoints and empty targets ([#62](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/62)) ([858460e](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/858460ec4e78c658a0ec52f91b2bc7bc409c6c0c))

## [0.1.6](https://github.com/j0sh3rs/external-dns-controld-webhook/compare/v0.1.5...v0.1.6) (2026-12-22)


### Bug Fixes

* **examples:** set policy as a chart value and add adoption assets ([#57](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/57)) ([f05dbb3](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/f05dbb323f56aa4a3ae25982e486889137809d3e))

## [0.1.5](https://github.com/j0sh3rs/external-dns-controld-webhook/compare/v0.1.4...v0.1.5) (2026-12-21)


### Bug Fixes

* **provider:** treat a folder rule on the same hostname as a collision ([#55](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/55)) ([3a68c5e](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/3a68c5ec11ca187753ce4b9f8dbf61c8a70d0e77))

## [0.1.4](https://github.com/j0sh3rs/external-dns-controld-webhook/compare/v0.1.3...v0.1.4) (2026-12-21)


### Features

* **provider:** reject bad profile designators instead of guessing ([#52](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/52)) ([9b9df92](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/9b9df9203ed59a74ee3848f0e52c2a3a5e449068))


### Bug Fixes

* **deps:** update sigs.k8s.io/external-dns digest to 2da0477 ([#51](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/51)) ([1c14b43](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/1c14b43749b61862a93b2d245d31ed38a9b8fcbc))
* **provider:** retry a failed recreate once and count recreate failures ([#46](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/46)) ([3e86891](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/3e86891f7c41e33e6ffcfa43f8810f7be255da5f))

## [0.1.3](https://github.com/j0sh3rs/external-dns-controld-webhook/compare/v0.1.2...v0.1.3) (2026-12-21)


### Features

* **server:** add /readyz and Prometheus metrics ([#35](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/35)) ([6573251](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/65732516299cf41b7f374a0e4b314f87b0d4644e))


### Bug Fixes

* **controld:** fail on unparseable list responses and add client tests ([#31](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/31)) ([a5ac9fe](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/a5ac9fe3dc8682be9b49754d01c5eabf3af379b2))

## [0.1.2](https://github.com/j0sh3rs/external-dns-controld-webhook/compare/v0.1.1...v0.1.2) (2026-12-21)


### Features

* **controld:** require https for CONTROLD_API_URL ([#26](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/26)) ([1900443](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/1900443f9d7dda861c65bc2db53ab520b044df59))


### Bug Fixes

* **controld:** stop the sync after a 429 and surface Retry-After ([#29](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/29)) ([1281a7f](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/1281a7fe7bf2540ca41f044427f586883dd67124))
* **deps:** update sigs.k8s.io/external-dns digest to fa79535 ([#25](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/25)) ([3dafdd9](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/3dafdd9fac937de4e5bf3e4a0a6cee830c8ee053))

## [0.1.1](https://github.com/j0sh3rs/external-dns-controld-webhook/compare/v0.1.0...v0.1.1) (2026-12-21)


### Bug Fixes

* **ci:** emit X.Y image tag from release-please outputs ([#24](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/24)) ([8ebd852](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/8ebd852b381ee9cb276221eeb29be761fa3d3624))
* **deps:** update sigs.k8s.io/external-dns digest to b266281 ([#3](https://github.com/j0sh3rs/external-dns-controld-webhook/issues/3)) ([0442dce](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/0442dce6952cd258a61acdaeab3068126538960a))

## 0.1.0 (2026-12-21)


### Features

* **controld:** add Control D webhook provider for ExternalDNS ([90dde7f](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/90dde7f1914b51b58692acb3b111996999b9f72b))


### Bug Fixes

* **ci:** satisfy golangci-lint and pin first release to 0.1.0 ([b43431a](https://github.com/j0sh3rs/external-dns-controld-webhook/commit/b43431aa0a6ee1f4e1a5f1632c2c4666a10eb333))

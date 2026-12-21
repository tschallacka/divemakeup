<div align="center">

<p>
  <strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a> · <a href="./README.zh-TW.md">繁體中文</a> · <a href="./README.ja.md">日本語</a> · <a href="./README.ko.md">한국어</a> · <a href="./README.de.md">Deutsch</a> · <a href="./README.es.md">Español</a> · <a href="./README.fr.md">Français</a>
</p>

<p>
  <img src="./docs/assets/readme/en/hero.svg" width="100%" alt="Dive Makeup — Source-available cross-platform Skydive alternative, real-time visual desktop tutor and controllable AI Computer Use companion in 100% Go and MyGo Native GPU" />
</p>

<p>
  <strong>Source-available, cross-platform Skydive alternative</strong> — a 100% Go + MyGo Native GPU real-time visual desktop tutor &amp; controllable AI Computer Use companion for macOS 14+, Windows 10/11, and Linux (Wayland &amp; X11).
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/Website-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="Website dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="Latest Release" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="CI Status" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/Default%20Mode-M1%20Read--Only-059669?style=flat&labelColor=ECFDF5" alt="M1 Read-Only Default" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-red.svg" alt="License: MITNC-1.0" /></a>
</p>

<p>
  <a href="#looking-for-a-source-available-skydive-alternative">Skydive Alternative</a> ·
  <a href="#product-screenshots">Screenshots</a> ·
  <a href="#whats-new-in-v079">What's New in v0.7.9</a> ·
  <a href="https://dive.makeup/skills">Skills Catalog</a> ·
  <a href="#downloads--platform-support">Downloads</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#architecture--isolation">Architecture</a> ·
  <a href="#qa-fuzzing--real-os-e2e">QA &amp; Verification</a> ·
  <a href="#roadmap">Roadmap</a> ·
  <a href="#design-records--compliance">Compliance</a>
</p>

</div>

---

> [!WARNING]
> **Official Website & Anti-Phishing Notice**
>
> **[https://dive.makeup](https://dive.makeup)** is the **ONLY** official website of Dive Makeup, and **[https://github.com/web-casa/divemakeup](https://github.com/web-casa/divemakeup)** is the **ONLY** official source repository and release channel.
>
> Look-alike domains such as `divemakeup.cn`, `divemakeup.com`, or any other similarly named domains are **NOT** affiliated with this project and may host malware, tampered installers, or scams. Please download binaries **only** from [GitHub Releases](https://github.com/web-casa/divemakeup/releases) or [https://dive.makeup](https://dive.makeup), and verify `SHA256SUMS.txt`.

## Looking for a Source-Available Skydive Alternative?

If you like the live screen-annotation and voice-guided desktop workflow pioneered by **OpenAI Skydive**, but need **Windows 10/11 &amp; Linux support**, **macOS 14+ compatibility**, **source-available auditability**, or **bring-your-own models (BYOK) &amp; local `$0` tutoring**, **Dive Makeup** is built cleanly from scratch for that exact role:

| Dimension | OpenAI Skydive (Proprietary) | Dive Makeup v0.7.9 (Source-Available Alternative) |
| :--- | :--- | :--- |
| **OS Support** | macOS 26+ only at launch | **macOS 14+ (`arm64`/`amd64`)**, **Windows 10/11 (`amd64`/`arm64`)**, **Linux Wayland &amp; X11 (`amd64`/`arm64`)** |
| **License &amp; Runtime** | Closed-source companion inside ChatGPT | **100% Clean-Room MITNC-1.0** (`LicenseRef-MITNC-1.0`, source-available) pure Go + MyGo `v1.0.0-beta.14` Native GPU (~30 MB RSS, zero Electron / WebView) |
| **Models &amp; Pricing** | Locked to ChatGPT Pro / Business Premium | **4-Tier BYOK Model Studio + 5-Backend Local Engine** — Realtime (Qwen Omni, Gemini Live, OpenAI `gpt-realtime-2.1`, Doubao, Custom), L1 Decision, L2 Grounding (`ParentTitle > Name` AX/UIA + SoM + VLM), L3 Planner, plus Built-in / Ollama / LM Studio / Lemonade / oMLX |
| **Desktop Skills** | Proprietary workflows | **13 Official Signed Visual Skills** ([`dive.makeup/skills`](https://dive.makeup/skills)) — MITNC-1.0 (formerly Apache-2.0 in `v0.6.0`–`v0.7.6`), read-only (`guide_only` / `L0`), zero-script packs with offline Ed25519 signing, `agentskills.io` `SKILL.md` compatibility &amp; **Record a Skill** |
| **Default Permissions** | High-privilege desktop automation | **M1 Read-Only by Default** (zero OS write packages linked; explicit opt-in for M1.5 writes; third-party cloud AI consent gate; **S01–S32** security matrix) |
| **Agent Interop** | Closed runtime | **MCP 2.0 (`stdio` + loopback HTTP/SSE)** with Observe-First guard, `<15ms` preemptive stop, LIFO `ActionJournal` undo &amp; SQLite WAL VFS |

---

## Product Screenshots

Every screenshot below is captured directly from Dive Makeup `v0.7.9` running natively on macOS (2× Retina CoreText SF Pro) and Windows 11 24H2 (Direct3D 11).

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/macos-real-desktop.png" width="100%" alt="Dive Makeup floating LiveBar on real macOS desktop" />
      <br /><sub><strong>Real macOS Desktop (2× Retina)</strong> — Native menu bar + floating click-safe LiveBar &amp; Control Center</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/windows-real-desktop.png" width="100%" alt="Dive Makeup LiveBar and Master-Detail Control Center on real Windows 11 24H2 desktop" />
      <br /><sub><strong>Real Windows 11 24H2 (D3D11)</strong> — True transparent Floating Island + Master-Detail Control Center &amp; native icon</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/onboarding-models.png" width="100%" alt="Dive Makeup Symmetric 2+2 Model Setup Onboarding" />
      <br /><sub><strong>Symmetric 2+2 Model Setup (NEW)</strong> — Multi-model AI platforms, read-only CLI subscription bridges, 5-backend local LLMs &amp; API keys</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/skills-practice.png" width="100%" alt="Dive Makeup 8-Locale Desktop Skills and Practice" />
      <br /><sub><strong>Desktop Skills &amp; Practice (NEW)</strong> — 13 official signed visual skills across 8 UI languages + Record a Skill</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-cli-bridge.png" width="100%" alt="Dive Makeup Read-Only CLI Subscription Bridge Panel" />
      <br /><sub><strong>CLI Subscription Bridge (NEW)</strong> — Verified read-only Codex, OpenCode, Claude Code, Pi &amp; Tier-2 CLI bridges (Direct builds)</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-models.png" width="100%" alt="Dive Makeup Control Center Primary Model and Scene Profiles" />
      <br /><sub><strong>Master-Detail Model Studio (Required Primary)</strong> — Qwen3.8 Omni, Gemini 4 Live, OpenAI Realtime, Doubao-Seed-Realtime-1.0 &amp; Custom / Responses API</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-decision.png" width="100%" alt="Dive Makeup Control Center Role Routing for L1 Decision, L2 Grounding, and L3 Planner" />
      <br /><sub><strong>Role Routing (L1 / L2 / L3)</strong> — Independent routing for Decision, Visual Grounding, Deep Planner &amp; Voice</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-local-engine.png" width="100%" alt="Dive Makeup 5-Backend Local Engine (Built-in llama-server, Ollama, LM Studio, Lemonade, oMLX)" />
      <br /><sub><strong>5-Backend Local Engine</strong> — Managed <code>llama-server</code> (Thin &amp; Bundled) + Ollama / LM Studio / AMD Lemonade / Apple oMLX</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-grounding.png" width="100%" alt="Dive Makeup API Keys Vault stored securely in OS Keychain" />
      <br /><sub><strong>10-Platform OS Keychain Vault</strong> — Unified native credential storage with per-provider connection probes</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-permissions.png" width="100%" alt="Dive Makeup Control Center Screen and Permissions with multi-display cards" />
      <br /><sub><strong>Screen &amp; Permissions</strong> — Explicit per-display authorization with visual display cards</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/isolated-approval.png" width="100%" alt="Dive Makeup M1.5 Isolated Approval Window with armed fresh pointer gesture" />
      <br /><sub><strong>460×280 Safe-Corner Approval</strong> — Separate OS process synced via <code>MsgApprovalWindowBounds</code> + 350ms armed click</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/replay-timeline.png" width="100%" alt="Dive Makeup Native GPU Replay Timeline" />
      <br /><sub><strong>Native GPU Replay Timeline</strong> — Sanitized step-by-step audit playback with overlay projection</sub>
    </td>
  </tr>
</table>

<details>
<summary><strong>More 2× Retina Screens (Onboarding Welcome, Offline Sandboxes, Privacy &amp; General Settings)</strong></summary>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/onboarding-welcome.png" width="100%" alt="Dive Makeup Onboarding Welcome Wizard" />
      <br /><sub><strong>Zero-Friction Onboarding</strong> — Read-only M1 tutor intro &amp; instant offline sandbox entry</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/onboarding-practice.png" width="100%" alt="Dive Makeup Offline Sandbox Practice" />
      <br /><sub><strong>3 Built-in Offline Sandboxes</strong> — Try live circling &amp; verification immediately with zero API key</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-privacy.png" width="100%" alt="Dive Makeup Privacy and Budget Guardrails" />
      <br /><sub><strong>Privacy &amp; Budget Guardrails</strong> — Password-manager auto-pause, Private Mode &amp; spend caps</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-general.png" width="100%" alt="Dive Makeup General Settings with 8 Languages, Appearance, LiveBar Position and Shortcuts" />
      <br /><sub><strong>General Settings</strong> — 8 UI languages, light/dark/system theme, LiveBar dock position &amp; global shortcuts</sub>
    </td>
  </tr>
</table>

</details>

---

## What's New in v0.7.9

`v0.7.9` introduces **4-mode Operation Safety (`Full Auto` for VMs + friction-free `AI Auto` + inline switchers)**, the **Opensky / Freefall 60fps mouse-following AI cursor companion**, **Windows 11 MSIX &amp; multi-instance `--mcp-stdio` pool hardening (`#16`)**, a **first-class OpenCode Go multi-model preset with reasoning-model compatibility (`#17`)**, and **macOS post-approval focus recovery, pixel-patch tolerance &amp; trackpad click hardening (`#18`)**, building on `v0.7.8`'s 10x Skydive engine, Opensky-smooth unified one-bar UX, FluidCursor, realtime voice-to-action, and **`MIT + NO CLAUDE License (MITNC-1.0)`**:

| Pillar | Capabilities Delivered in v0.7.9 |
| :--- | :--- |
| **4-Mode Operation Safety &amp; Inline Switchers** | New **`Full Auto` (`full_auto`)** tier for VMs &amp; sandboxes (100% zero approval popups across terminal, installs, deletes, cross-app &amp; unmasked VM password/admin prompts; anti-keystroke physical-pointer confirmation guard; preserves `&lt;15ms` `Esc` / `[■ Stop]` / voice `"Stop"` emergency stop &amp; OS lockscreen fail-closed protection); friction-free **`AI Auto` (`relaxed_safe`)** where everyday app launches (`open_app "Safari"`, `Notes`, `VS Code`), window switching (`Cmd+Tab` / `FocusWindow`), tab close (`Cmd+W`) &amp; multi-app clicks flow without popups even in web-tainted sessions (prompting only for real shells/terminals, payments, destructive deletes, password managers, or full app quit); and instant 1-click 4-mode selector (`Full Auto | AI Auto | Ask First | Read-Only`) on the **first screen of Floating Bar Settings** AND inside the **isolated `dive-approval` dialog** (reactive 8-locale localization). |
| **60fps Mouse-Following AI Cursor Companion** | Out-of-the-box Opensky / Freefall 60fps mouse-following AI cursor companion across macOS, Windows &amp; Linux while AI is thinking or executing: glowing arrow + 2D FluidCursor comet ribbon + live phase pill (`Thinking...` / `Click` / `Typing` / `✓`), smooth glides to target controls (including zero-cursor macOS `AXPress` direct clicks) with `28ms` fast-step visual polling, and `0%` idle load when hidden. |
| **Windows 11 MSIX &amp; `--mcp-stdio` Pool Hardening (`#16`)** | Handle-free Win32 `FindFirstFile` reparse-tag verification for `AF_UNIX` sockets inside MSIX `Wcifs`-virtualized `%LOCALAPPDATA%\Temp`, automatic per-session isolated SQLite/`InputLedger` state directories (plus `--data-dir` / `DIVE_DATA_DIR`) so concurrent MCP host connection pools and the Dive Makeup GUI run simultaneously with zero lock collisions, and 1000Hz Windows mouse hook queue resilience. |
| **OpenCode Go Preset &amp; Reasoning-Model Compatibility (`#17`)** | Native **OpenCode Go** (`opencode.ai/inference/go/v1`) multi-model AI platform preset (`deepseek-v4.1-flash`, `glm-5.4`, `kimi-k3.1-pro`, `minimax-m4`, `qwen3.8-flash`, plus custom model input); automatic anonymous per-session `x-opencode-session` routing headers across Classic Planner, Realtime/Custom Tutor, L1 Decision, L2 Visual Grounding, TurnJudge, and connection probes; model-aware reasoning suppression (`thinking: {"type": "disabled"}` with automatic fallback to `reasoning_effort: "low"` for always-reasoning models, `&lt;think&gt;` block stripping, 2048-token budget &amp; 45s planner timeout); and automatic text + Top-40 AX control fallback for text-only models. |
| **macOS Post-Approval Focus Recovery, Patch Tolerance &amp; Trackpad Hardening (`#18`)** | Immediate pre-RPC `dive-approval` dismissal before focus recovery, post-approval `TargetRevision` focus-bounce resilience preserving strict window-instance &amp; bounds checks, `240x108` RGB pixel-patch verification without 1-LSB SHA-256 titlebar tint preemption (with 90ms post-approval repaint settle), and trackpad micro-drag exclusion strictly inside the approval dialog. |

<details>
<summary><strong>v0.7.8 Highlights (10x Skydive Execution Engine, FluidCursor 2D Comet Motion &amp; Realtime Voice-to-Action)</strong></summary>

`v0.7.8` *(merging `v0.7.7` directly into `v0.7.8`)* delivers a **10x out-of-the-box Skydive execution engine**, **FluidCursor 2D comet motion with 0ms post-speech visual feedback**, **realtime voice-to-action with `<30ms` stop-by-voice & clarification resume**, and **deep macOS / Windows / Linux cross-platform hardening** under **`MIT + NO CLAUDE License (MITNC-1.0)`**:

| Pillar | Capabilities Delivered in v0.7.8 |
| :--- | :--- |
| **10x Skydive Execution Engine** | Broker-audited `open_url` / `open_app` (`<100ms` direct navigation), single-turn micro-batches (`actions[1..4]`), live Top-40 Accessibility (AX) control index with exact `element_id` targeting, multi-signal `PostVerifier`, per-action no-change loop circuit breaker, post-scroll settle, and single-key vision defaults (`Planner.SendImage = true` for Bailian, Gemini, OpenAI, OpenRouter, SiliconFlow, GLM) with generic OpenRouter upstream consent disclosure. |
| **FluidCursor 2D Comet Motion &amp; 0ms Feedback** | Instant `0ms` rotating 270° ice-blue thinking scan ring upon speech/Enter, speed-driven 2D comet trail fusion (`240–1050 px/s`), 5 semantic cursor shapes (`Thinking`, `Arrow`, `PressPulse`, `IBeam`, `ScrollChevron`), calm top-center takeover toast (zero idle mouse-move spam), and experimental Windows Direct System FluidCursor. |
| **Realtime Voice-to-Action &amp; Stop-by-Voice** | `0ms` voice execution for Qwen Omni &amp; OpenAI Realtime (`input_audio_transcription` + `item_id` isolation), `&lt;30ms` local 8-locale voice stop (`"停" / "stop"`), one-turn ambiguity clarification ask-back &amp; resume, 1-click local Whisper voice fallback, and live menu-bar task timer. |
| **Opensky-Smooth Unified Bar, Coexistence &amp; `&lt;250ms` Micro-Commands** | Unified floating one-bar summon (`Summon = Listen + Type`; typing auto-stops mic) with adaptive local Speak-and-Go VAD (`~340ms` short commands / `~920ms` sentences), instant focus yield back to the target window with a fixed `Stop` slot, and auto-reopen with retained prompt on failure; default `coexist` mouse takeover mode (prevents accidental desk nudges from aborting tasks while `Esc`, keyboard, clicks, drags, wheel &amp; voice `"Stop"` preempt in `&lt;15ms`; optional `strict` mode in Control Center); macOS zero-cursor `AXPress` direct click &amp; non-clobbering clipboard fast-paste (`NSPasteboard` / Win32 Clipboard preserving rich formats and restoring prior plain text); plus `&lt;250ms` 0-token desktop micro-commands (scroll, 15s contextual `"a little more / scroll back"`, single-step URL/app open, safe browser hotkeys), `"show numbers"` (`1..24` async badges over live desktop &amp; Safari `AXWebArea` controls for `"click 2"`), and smooth in-browser `AI Auto` (retaining hard L3 approval floors for payments, deletes, passwords &amp; cross-app/terminal escalation). |
| **Cross-Platform Deep Hardening &amp; MITNC-1.0** | macOS ScreenCaptureKit app-level self-exclusion (`excludingApplications`, eliminating false self-pollution blocks), macOS non-US keyboard layout (`UCKeyTranslate` for AZERTY/QWERTZ/Dvorak) &amp; granular permission cause propagation, Windows dual-monitor focus wait, Linux native pure-Go Wayland (`zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal + X11 `XTEST`) &amp; `evdev` physical takeover guard, and migration to **`MIT + NO CLAUDE License (MITNC-1.0)`**. |

</details>

<details>
<summary><strong>v0.7.6 Highlights (AI Auto-Operate Defaults, One-Click Mode Switchers &amp; Hardened Execution)</strong></summary>

`v0.7.6` makes **AI Auto-Operate Mode the default on direct builds**, adds **one-click mode switchers across every surface**, enables **automatic screenshot support in execution mode**, introduces **one-click macOS Accessibility &amp; Input Monitoring prompts**, and **hardens execution &amp; policy consistency**:

| Pillar | Capabilities Delivered in v0.7.6 |
| :--- | :--- |
| **Default AI Auto-Operate (Direct Builds)** | Direct builds launch straight into `controlled_exec` + `ApprovalTierRelaxedSafe` while keeping `SafetyBroker` non-bypassable hard floors (passwords, payments, delete/send, window-close, terminal Enter, live mouse takeover, `Esc` emergency stop); MAS App Store builds stay strictly Read-Only. |
| **One-Click Mode Switchers Everywhere** | Compact LiveBar &amp; QuickInput mode badge, QuickSettings 3-segment switcher (`AI Auto` / `Approval` / `Read-Only`), and Control Center `Execution Mode &amp; Safety` card (persisted across restarts without silently relaxing `strict`/`standard` tiers). |
| **Automatic Execution Screenshots** | `vendor_fallback` and `config.provider.custom` automatically send screenshots when targeting loopback local inference or when capability-scoped `&lt;provider&gt;:screen` consent is granted (no redundant `Planner.SendImage` toggle; `ax_only` remains strictly respected). |
| **One-Click macOS Permission Prompts** | Actionable banners across LiveBar, QuickInput, QuickSettings, and Control Center jump straight to macOS System Settings (`Privacy_Accessibility` / `Privacy_ListenEvent`) via allowlisted `dive-launcher` IPC with instant retry. |
| **Security &amp; Hardening** | Atomic `policyRevision` handoff before `executor.Execute`, fail-closed config corruption recovery, `--mcp-stdio` honors saved `approval_tier`, `reconcileBrokerTier` on hot-switch errors, and shared `ClassifyRemoteAIProviderID` single source of truth. |

</details>

<details>
<summary><strong>v0.7.4 Highlights (Logo-Echoing AI Action Cursor &amp; 270° Guidance Ring)</strong></summary>

`v0.7.4` introduces the **Logo-Echoing AI Action Cursor &amp; 270° Guidance Ring** across both read-only M1 Tutor / Desktop Skills ghost cues and M1.5 real-time controlled execution visual feedback, with zero-plaintext typing safety and 4-level motion controls across all 8 locales:

| Pillar | Capabilities Delivered in v0.7.4 |
| :--- | :--- |
| **Logo-Echoing AI Action Cursor &amp; 270° Ring** | Unified brand-derived vector cursor dart + open-quadrant 270° guidance ring shared by M1 read-only Tutor / Desktop Skills ghost cursors and M1.5 live execution visual feedback (`SafetyBroker` → sanitized `uiclient.ActionVisualFeedback` → `OverlayManager`). |
| **Zero-Plaintext Typing &amp; 8-Locale Badges** | Typing actions strictly display a localized `Typing` micro-badge (never echoing plaintext or secrets). State badges (`Pending`, `Not approved`, `You took over`), action verbs (`Click`, `Double`, `Right`, `Drag`, `Scroll`, `Focus`), and safe hotkey chips localize across all 8 UI languages (`en`, `zh-CN`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`). |
| **4-Level Motion Intensity &amp; Safe Lifecycle** | `Follow system` / `Full` / `Subtle` / `Off` selector in Control Center → General plus an instant-apply Quick Settings cycle control, stale-epoch filtering, bounded terminal TTL fade-clear (`650ms`/`750ms`/`1800ms`), and immediate `0ms` clear on Stop / emergency stop. |

</details>

<details>
<summary><strong>v0.7.3 Highlights (Native Linux M1 Capture, Idle Mic Auto-Start &amp; Reasoning Fixes)</strong></summary>

`v0.7.3` brings **native Linux M1 read-only screen capture (Issue #14, `CGO_ENABLED=0` via `purego`)**, **full-platform idle Mic auto-start**, and **high-ROI proxy, security &amp; reasoning-model fixes** on top of `v0.7.2`:

| Pillar | Capabilities Delivered in v0.7.3 |
| :--- | :--- |
| **Linux M1 Native Capture (Issue #14)** | Pure-Go `CGO_ENABLED=0` capture via `purego` on **Wayland** (`org.freedesktop.portal.ScreenCast` + PipeWire + persistent `restore_token` + D-Bus ScreenSaver lock check) and **X11** (`libX11` + `libXrandr` + own-window/sensitive-window masking). Linux `.deb`/`.rpm`/`.pkg.tar.zst`/`.tar.gz` artifacts retain `-preview` (Arch AUR: `divemakeup-bin` / `divemakeup`); **Linux M1.5 Controlled Execution is Preview / Planned** (macOS &amp; Windows have full M1.5 execution). |
| **Idle Mic Auto-Start** | Pressing Mic while idle now starts the session cleanly on all platforms instead of displaying a misleading `"Sensitive Settings Changed"` warning. |
| **Proxy &amp; Update-Check Resilience** | Added `http.ProxyFromEnvironment` (`HTTPS_PROXY` / `NO_PROXY`) to **OpenAI / Custom / Doubao** HTTP transports, plus GitHub API 403/429 rate-limit detection with unauthenticated HTML redirect fallback in opt-in update checks. |
| **Security &amp; Reasoning-Model Fixes** | Escapes Hangul filler runes (`U+115F`/`U+1160`/`U+3164`/`U+FFA0`) in `cmd/dive-approval` and rejects them in workflow variables; raises reasoning-model `max_tokens` headroom in `TurnJudge` (`512` / `128` when thinking disabled) and OpenAI-compat VLM grounding (`512`); tolerates UTF-8 BOM in strict JSON config parsing; sends Gemini Live `mediaResolution: "MEDIA_RESOLUTION_HIGH"` when screen sharing is allowed; and upgrades `cloudflare/circl` to `v1.6.3`. |

</details>

<details>
<summary><strong>v0.7.1 – v0.7.2 Highlights (Windows 11 True Transparency, 2+2 Setup &amp; 10-Platform Vault)</strong></summary>

`v0.7.2` delivers **true transparent Floating Island &amp; MiniOrb compositing on Windows 11**, **pre-probe `WDA_EXCLUDEFROMCAPTURE` activation**, and **AB-BA deadlock elimination**, building directly on `v0.7.1`'s **symmetric 2+2 Model Setup**, **10-platform OS Keychain Key Vault**, **8-locale Desktop Skills**, and **broker-synced `460×280` safe-corner isolated approval**:

| Pillar | Capabilities Delivered in v0.7.1 – v0.7.2 |
| :--- | :--- |
| **260×44 Floating Island + 44×44 MiniOrb** | Smooth free dragging and **true transparent compositing on Windows 11** (zero DWM Acrylic slab or ghosting) and **macOS 26 Tahoe**, paired with the collapsible `44×44` MiniOrb and `368px` quick-settings `IslandSheet`. |
| **Symmetric 2+2 Model Setup Onboarding** | Upgraded 4-step Glacier Ceramic wizard choosing cleanly between **Multi-Model AI Platforms**, **Read-Only Subscription CLI Bridges** (Direct builds), **5-Backend Local LLMs**, and **Standard API Keys**, complete with role-typed recommended model chips and custom model IDs. |
| **10-Platform OS Keychain Key Vault** | Unified native Keychain vault spanning 10 platforms (incl. **Zhipu BigModel**, **ModelScope**, **Vercel AI Gateway**, **AMD Lemonade**, and **Apple oMLX**) plus persistent custom **Ollama / LM Studio loopback ports**. |
| **13 Official Desktop Skills in 8 UI Languages** | All 13 official signed visual skills now localize cleanly across **8 UI languages** while preserving **canonical English `SKILL.md` definitions** and strict **official provenance isolation** inside the unified **Skills &amp; Practice** pane. |
| **Security &amp; Stability Hardening** | Broker-synced **`460×280` safe-corner isolated approval** (`MsgApprovalWindowBounds`), **pre-probe Windows `WDA_EXCLUDEFROMCAPTURE` activation**, **AB-BA deadlock elimination**, **8-locale UAC &amp; system-anchored Polkit privacy floor**, zero-regex full-string **`RedactUserHomePath`**, and standard **`Apache-2.0` `LICENSE`**. |

</details>

<details>
<summary><strong>v0.7.0 Foundation Highlights (Floating Island Architecture, 10-Platform Registry &amp; Issues #11 / #12)</strong></summary>

`v0.7.0` reimagined the everyday desktop companion experience with a **redesigned Floating Island (`260×44` LiveBar + `368px` IslandSheet + 8-row Quick Settings)**, **4-step cinematic Onboarding with 1+3 AI setup**, a **10-platform single-key Registry &amp; out-of-process read-only CLI subscription bridges**, **real-time audio RMS Mascot &amp; next-gen overlay motion**, and **full 8-locale tutoring &amp; macOS display reliability (Issues #11 &amp; #12)**:

| Pillar | Capabilities Delivered in v0.7.0 |
| :--- | :--- |
| **Floating Island &amp; Quick Settings** | Always-accessible **`260×44` non-focusing floating LiveBar** (collapses to a `44×44` mini-orb, snaps smoothly to screen edges, hides cleanly when `IslandSheet` expands so there is zero double-bar overlap), paired with a focusable **`368px` frosted-glass `IslandSheet`** featuring dynamic reply height, an **8-row instant-apply Quick Settings drawer** (`Your AI`, `Desktop Skills`, `Voice & Sound`, `Safety`, `Access`, `Shortcut`, `Show in / Open at login`, `More` with live `Custom Instructions` &amp; `What you can say`), **13 zero-latency (`0ms`) M1-safe local commands** (EN/ZH), and a deduplicated native tray / menu bar menu. |
| **4-Step Cinematic Onboarding &amp; 1+3 AI Setup** | **`720×596` Deep-Dive Gauge** linear 4-stage onboarding: `Welcome` (simulated preview &amp; 3s offline Sandbox CTA) → `Permissions` (Finder reveal &amp; Text-Only mode) → `Choose your AI` 1+3 picker (locale-aware Hero card: Alibaba Cloud Bailian for ZH / Google Gemini 4 Live for EN+, background Local model download, **10-platform API Key Registry**, and **Zero-Key CLI Subscription Bridges**) → `Practice` coach card &amp; unified `CmdOrCtrl+Shift+Space` shortcut. |
| **10-Platform Key Registry &amp; CLI Bridges (`!mas && !msstore`)** | Unified transactional **10-platform API key registry** (`Bailian/DashScope`, `Google Gemini`, `OpenAI`, `Volcengine Doubao` with honest dual-key separation, `DeepSeek`, `Zhipu BigModel`, `ModelScope`, `OpenRouter`, `Vercel AI Gateway`, and `Custom/LAN` with opt-in `AllowLANPlaintextHTTP` excluding IPv6 IMDS). Out-of-process read-only **CLI subscription bridges** inside `cmd/dive-runtime` (`Codex App-Server`, `OpenCode ACP`, `Claude Code`, `Pi RPC`, plus Tier-2 ACP bridges) stay isolated behind `MsgCLIBridge` (`RoleUI` only) and are compiled out of Mac App Store (`-tags=mygo_appstore,mas`) &amp; Microsoft Store (`-tags=msstore`) builds (Gate 7: zero `os/exec` in store binaries). |
| **Real-Time Audio RMS, Earcons &amp; Overlay Motion** | Lock-free atomic audio RMS side-tap driving a **9-state expressive Mascot &amp; live waveform**; echo-safe audio earcons (`PlayCueFloat32`) gated behind `EchoGate`; **WCAG AA (`>= 4.5:1`)** contrast-verified theme tokens with OS-native radii/vibrancy; click-through inverse **Spotlight scrim**, dual-stroke progressive annotations, WCAG-adaptive numbered badges (`1/2/3`), **ghost cursor + click ripples**, and two-stage `Esc` control. |
| **Security, Localization &amp; macOS Display Fix (Issues #11 &amp; #12)** | Hardened `cmd/dive-approval` with single-point bounded Unicode control/bidi/`U+2028`/`U+2029` escaping, fail-closed truncation, `OnShow`-only arming, and full **8-language localization**. **Issue #11**: default AI Tutor replies now follow the active system/UI language across all 8 locales (`en`, `zh`, `zh-TW`, `ja`, `de`, `ko`, `es`, `fr`), alongside 8-locale coverage across Onboarding, Quick Settings, Tray, and `dive-approval`. **Issue #12**: auto-prunes stale disconnected `CGDirectDisplayID` ghost entries on toggle/Save (with transparent warning), fixes `ShareFollowActive` fallback, replaces silent ScreenCaptureKit empty-display drops with actionable diagnostics, and upgrades `--doctor` to report exact authorized/missing display IDs. |

</details>

<details>
<summary><strong>v0.6.0 Highlights (Desktop Skills Ecosystem, Ed25519 Signing &amp; Dual-Store Readiness)</strong></summary>

`v0.6.0` launched the **Desktop Skills Ecosystem** at **[`dive.makeup/skills`](https://dive.makeup/skills)** — **13 official Apache-2.0, read-only (`guide_only` / `L0`), zero-script visual guidance packs** with offline **Ed25519 cryptographic signing**, **`agentskills.io` `SKILL.md` compatibility**, and interactive **Record a Skill** — alongside **Dual-Store Compliance &amp; Packaging Readiness** for Mac App Store and Microsoft Store:

| Pillar | Capabilities Delivered in v0.6.0 |
| :--- | :--- |
| **Desktop Skills Ecosystem ([`dive.makeup/skills`](https://dive.makeup/skills))** | **13 official Apache-2.0, read-only (`guide_only` / `L0`), zero-script visual guidance packs**: 6 built-in Starter skills + 7 Community Catalog skills covering **Adobe Photoshop, Figma, Blender, DaVinci Resolve, OBS Studio, VS Code, Docker Desktop, GitHub Desktop, Proxmox VE, Cloudflare Dashboard, WordPress, Microsoft Excel, and Finder / File Explorer**, backed by a full **8-language interactive web catalog** with dedicated detail pages. |
| **Offline Ed25519 Signing &amp; Integrity** | Every catalog release is verified offline with **Ed25519 cryptographic signing** (`release.json.sig`), monotonic anti-rollback **`release_seq`**, revocation list checks, and **in-memory SHA-256 verification** before installation — zero unsigned or tampered packs can land on disk. |
| **`SKILL.md` Compat, Record a Skill &amp; Step Navigation** | Standard **`agentskills.io` `SKILL.md` compatibility fallback**, interactive **Record a Skill** draft capture with hash-bound approval, and **bidirectional step navigation (`Prev` / `Next` / `Skip`) + Dry-Run preview** inside both Control Center and LiveBar. |
| **Dual-Store Compliance &amp; Consent Gate** | Explicit **third-party cloud AI data-sharing consent gate** with one-click revocation (local &amp; offline sandbox sessions exempt), backed by a published zero-telemetry **[Privacy Policy](https://dive.makeup/privacy)** and **[Support Center](https://dive.makeup/support)**. |
| **Channel-Isolated Store Packaging** | Cleanly separated store build tags: **`-tags=mygo_appstore,mas`** (Mac App Store with **0-SPI gate**) and **`-tags=msstore`** (Microsoft Store with **PerMonitorV2 DPI manifest** and **WACK 24/24 verified packaging pipeline**). |

</details>

<details>
<summary><strong>v0.5.0 – v0.5.3 Highlights (5-Backend Local Engine, 2× Zoom Grounding &amp; OS Hardening)</strong></summary>

`v0.5.3` expanded Dive Makeup's unified **Local Engine to 5 backends (`Built-in | Ollama | LM Studio | AMD Lemonade | Apple oMLX`)** across Primary, Decision L1, Grounding L2, Planner L3, and Speech STT/TTS, added **2× zoom grounding &amp; read-only Classic `inspect_roi` / `inspect_region`**, hardened **OS safety, screen-lock detection, Windows Unicode paths &amp; home-path redaction**, and shipped **Qwen single-transaction tool-call reconciliation, short-utterance anti-misfire confirmation &amp; official-host KV-cache keys** — building on `v0.5.0 – v0.5.2`:

| Pillar | Capabilities Delivered in v0.5.0 – v0.5.3 |
| :--- | :--- |
| **5-Backend Local Engine: AMD Lemonade &amp; Apple oMLX (`v0.5.3`)** | Unified **`Built-in | Ollama | LM Studio | Lemonade (:13305, auto /v1 -> /api/v1) | oMLX (:8000)`** across Primary, Decision L1, Grounding L2, Planner L3, and Speech STT/TTS (Lemonade Whisper/Kokoro + OpenAI TTS presets), with isolated per-port local Keychain slots (graceful headless Linux support) and scheduled `catalog-verify.yml` download link monitoring. |
| **OS Safety, Zoom Grounding &amp; Voice Hardening (`v0.5.3`)** | macOS `primary+tab -> ctrl+tab`, `cmd/alt+tab` L3 + `NeedsHand` approval floor, authoritative pre-approval coordinate-less scroll resolution, strict post-approval observation freshness, fail-closed 3-state lock/screensaver detection (AST-guarded `SystemParametersInfoW`), settle-only caret flicker filter, Windows Unicode short-dir fallback &amp; home-path redaction; 2× bilinear grounding zoom (`DecodeConfig` bomb guard + fail-closed sensitive-rect/multi-tile checks), Classic read-only `inspect_roi` / Anthropic `inspect_region` with deterministic crop-to-full unprojection &amp; `/v1/responses` grounding; zero synthetic prompt on empty/noise STT, opt-in short-utterance confirmation (8-language stop-word exemption), Qwen single-transaction tool reconciliation, multi-monitor batch LiveBar visual dodge, and official-host KV-cache keys. |
| **Unified Local Engine &amp; Hardened CDN Downloads (`v0.5.2`)** | First-class Local Engine across Primary &amp; Role Routing with strict loopback credential isolation and lossless Custom cloud draft switching; hardened HTTPS/443 CDN redirect allowlist (`xethub` / `cdn-lfs` / GitHub Releases, live-probed 17/17), symlink/SHA-256 verification on `Start()`, closed `local_llm_err:*` error codes (zero presigned URL/path/stderr leaks), verified single-source model catalog, decluttered uniform 2-tier chip scale, and bounded 252px 16:10 display authorization cards. |
| **Native Doubao Realtime & OpenAI Responses** | Added native **`Doubao-Seed-Realtime-1.0`** JSON V3 WebSocket primary provider with strict dual-key isolation (`openspeech.bytedance.com` vs Volcengine Ark), response-ID fencing & idle mute hints; added full-chain **OpenAI `/v1/responses`** (`"store": false` mandatory) across Custom Primary, L3 Planner, and `dive-runtime`. |
| **Pure-Go Voice UX & Full-Duplex Engine** | Unified `MicArbiter` / `MicLease` + production Hands-Free streaming, two-tier idle token protection (**60s soft sleep + 400ms Pre-roll ring** with monotonic `FrameSeq` & zero-duplicate wake, **10m hard idle disconnect**), decoder-read-driven `PlaybackReference` + opt-in experimental `CorrelatedEchoFilter`, capability-tiered 4-state `TurnJudge`, zero-free-text `SessionLedger` + `PoliteScheduler`, and offline zero-network `dive-launcher --replay-turns`. |
| **Master-Detail Studio & Built-in Local LLM** | Two-column Master-Detail Model Studio with required/optional role badges, cancellable per-role draft probes, collapsed 920×640-safe preset chips, embedded `llama-server` GGUF engine (Thin + Bundled packages), and 8-language UI + READMEs (`en`, `zh-CN`, `zh-TW`, `ja`, `ko`, `de`, `es`, `fr`). |
| **OS Focus, Audio & Diagnostic Hardening** | Broker post-approval bounded focus recovery wait (`<=400ms`), broker-authoritative `TargetPID` + fail-closed macOS/Windows `ActionFocusWindow` verification, WASAPI Bluetooth mic transient auto-recovery, LiveBar `WorkArea` dock persistence, Qwen `response.done` tool buffering, Gemini `inputTranscription`, whole-page vs cursor deictic resolution, and Gate-2d-compliant `SanitizedSupportReport` atomic `0600` export. |

</details>

<details>
<summary><strong>v0.4.1 – v0.4.2 Highlights (Glacier Silk UI, Safety S01–S32 &amp; Code Signing)</strong></summary>

`v0.4.2` refined the desktop experience on **MyGo `v1.0.0-beta.14`** with a redesigned **Primary / Role Routing / API Keys Vault** configuration workflow, Glacier Silk 2× Retina UI polish, and hardened safety &amp; signing guarantees (adversarial matrix **S01–S32**):

| Pillar | Capabilities Delivered in v0.4.1 – v0.4.2 |
| :--- | :--- |
| **Glacier Silk UI &amp; Simplified Model Studio** | Rebuilt **Models &amp; Keys** into three focused views (**Primary** with 4 one-click profiles, **Role Routing** for L1/L2/L3 &amp; Voice, and **API Keys Vault** backed by OS Keychain), paired with Fluent-inspired Glacier Silk surfaces and native CoreText/DirectWrite 2× typography. |
| **MyGo `beta.14` &amp; Interactive Controls** | Native `ui.ShortcutRecorder` in **Control Center → General** with atomic register-new-then-unregister-old rebinding, OS-reserved conflict blocking &amp; rollback, plus strictly opt-in **Check for Updates** in **About** (zero background network, SSRF-hardened official release API). |
| **Realtime Capability Catalog &amp; Harness** | Explicit modality/function-calling capability matrix (flagging GLM video-FC limitations &amp; verifying OpenAI `gpt-realtime-2.1` wire contracts), typed `RunPausedClarification` pauses, 3-turn unsubmitted planner refusal circuit breaker, interior-masked unchanged-screen advisory, and fail-closed `CheckpointState` resume. |
| **Defense-in-Depth Safety (S01–S32)** | Non-bypassable **`window_close` hard floor** (`Cmd+Q` / `Ctrl+Q` / `Alt+F4` / `Cmd+W` / `Ctrl+W` / `AXCloseButton` / 8-language close phrases), single trusted-boundary hotkey canonicalization (`primary+x`, `shift+enter`), pre-dispatch bounded `<=150ms` settle `VerifyTargetPatchStable` (never revives a drift mismatch), and bounded opt-in `<=24px` gentle mouse jitter dead-zone. |
| **Whiteboard Pointer &amp; AX Disambiguation** | New read-only **`AnnotPointer`** cursor-dart whiteboard primitive (with password-box exclusion &amp; epoch clearing) and privacy-redacted **`ParentTitle > Name`** AX/UIA disambiguation across macOS &amp; Windows. |
| **Code Signing Transparency** | Published formal **[Code Signing Policy](docs/CODE_SIGNING_POLICY.md)** (macOS Developer ID signing &amp; Apple notarization live on every release; Windows signing requires a commercial/organization Authenticode certificate or Microsoft Store signing under `MITNC-1.0`). |

</details>

<details>
<summary><strong>v0.4.0 Foundation (5-Phase Architecture Highlights)</strong></summary>

- **4-Tier Model Studio &amp; Profiles**: 4 one-click profiles (`Offline Practice`, `Local Private`, `Balanced Hybrid`, `Flagship Cloud`), L0/L1/L2/L3 + independent STT/TTS routing, opt-in CLI Subscription Bridges ([ADR-0006](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)), auto key-clear on `BaseURL` change.
- **Precision Perception &amp; Grounding**: Hybrid **AX/UIA → SoM → Numbered Nav → VLM** ([ADR-0005](docs/adr/0005-m15-optional-accessibility-boundaries.md)), 36-slot anti-overlap Set-of-Mark overlays, **Windows HDR SDR-White-Level LUT** calibration, and 6-clock latency telemetry.
- **Whiteboard DSL v2 &amp; `$0` GuideMode**: 60fps progressive vector ink strokes, `bbox` feedback + incremental `erase(ids)`, `$0` local GuideMode &amp; LocalWatcher, live barge-in steering, safe workflow templates, and LiveBar geometry dodge.
- **MCP 2.0 &amp; Formal Linux M4**: Observe-First Guard, `<15ms` preemptive stop, loopback HTTP/SSE MCP bridge, formal Linux Wayland/wlroots (8 transforms) + X11 support, `--doctor --json`, `--bench --json`, and 6-target `CGO_ENABLED=0` CI gates.

</details>

---

## How It Works

<p align="center">
  <img src="./docs/assets/readme/en/workflow.svg" width="100%" alt="Four-step safe visual tutoring and takeover workflow: Observe Privately, Guide Visually, Approve Writes, Takeover Anytime" />
</p>

- **Zero Self-Pollution**: Excludes its own floating LiveBar and annotation windows via native OS capture filters (`SCContentFilter` on macOS, `WDA_EXCLUDEFROMCAPTURE` on Windows, Portal/X11 exclusion on Linux) with region-mask fallback and automated self-pollution detection.
- **Privacy Hard Floors**: Automatically pauses or masks capture when password managers, OS authentication prompts, SecureInput fields, lock screens, or protected terminals take focus—plus explicit **Private Mode** locking capture to a single authorized app PID.
- **Built-In Offline Sandboxes &amp; Replay**: Practice visual annotations with zero API key or network access across 3 built-in mock workspaces, and inspect steps on a 100% native GPU Replay timeline.

---

## Downloads &amp; Platform Support

Download prebuilt installers from **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)**.

| Platform | Architectures | Release Packages | Status |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`, `.app.tar.gz` | **Full Native** — ScreenCaptureKit, CoreGraphics, AudioCapture, CGEventTap, optional AX grounding; Developer ID signing &amp; Apple notarization enabled on releases |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`, `-portable.zip` | **Full Native** — DXGI Desktop Duplication, HDR LUT tone-mapping, `WDA` exclusion, `SendInput`, Win32 UIA grounding &amp; low-level input hooks (currently unsigned; see [Code Signing Policy](docs/CODE_SIGNING_POLICY.md)) |
| **Linux (Wayland &amp; X11)** | `amd64`, `arm64` | `-preview.deb`, `-preview.rpm`, `-preview.pkg.tar.zst`, `-preview.tar.gz`, AUR `divemakeup-bin` / `divemakeup` | **M1 Read-Only + Native Wayland/X11 M1.5 Preview (`CGO_ENABLED=0` via `purego`)** — Wayland (`org.freedesktop.portal.ScreenCast` + PipeWire + `zwlr_virtual_pointer_v1` + `zwp_virtual_keyboard_v1` + `RemoteDesktop` Portal) &amp; X11 (`libX11` + `libXrandr` + `XTEST`), `evdev` physical takeover guard, wlroots 8-transform geometry, `SO_PEERCRED` IPC, MCP 2.0. Arch Linux: `sudo pacman -U DiveMakeup-*-linux-amd64-preview.pkg.tar.zst` or `yay -S divemakeup-bin`. |

---

## Quick Start

### 1. Build &amp; Launch Locally

Requires **Go 1.27.5** (`GOTOOLCHAIN=local`). Always launch through `dive-launcher`, which orchestrates sibling binaries and defaults to read-only Tutor mode:

```bash
# Build all 7 sibling binaries
go build -o bin/ ./cmd/...

# Launch Dive Makeup (defaults to read-only M1 Tutor UI; follows OS language across 8 locales)
./bin/dive-launcher --lang en
```

#### With Nix

The flake pins Go 1.27.5 and, on Linux, puts GTK4, Vulkan, X11, ALSA/PulseAudio and libsecret on the launcher's library path. It supports `aarch64-darwin`, `x86_64-linux` and `aarch64-linux`.

```bash
# Build and launch
nix run github:tschallacka/divemakeup -- --lang en

# Or from a checkout: build to ./result, or enter a shell with Go 1.27.5 and gopls
nix build
nix develop
```

On Linux outside NixOS, GPU drivers come from the host, so Vulkan may need [nixGL](https://github.com/nix-community/nixGL).

### 2. Diagnostics, Benchmarks, Zero-Network Eval &amp; MCP Setup

```bash
# Strictly read-only health check (zero network, zero secrets printed; supports --json)
./bin/dive-launcher --doctor --json

# Run built-in local micro-benchmarks (DSL parse p95, canvas error, stall rate)
./bin/dive-launcher --bench --json

# Run deterministic offline evaluation suite (3 sandboxes + DSL parser + L0 Decision rules)
./bin/dive-launcher --eval

# Print ready-to-paste Claude Desktop / Cursor / Codex MCP stdio config JSON
./bin/dive-launcher --print-mcp-config
```

<details>
<summary><strong>Developer Gates, License Audit &amp; Reproducible Local Packaging Commands</strong></summary>

```bash
# Full CI verification suite (Zero-MyGo gate, ADR-0002/0004/0005/0006 allowlists, AST Gates 2b–2e,
# 7 binaries x 6 targets CGO_ENABLED=0 cross-compile, unit tests, CGO_ENABLED=1 -race, go vet)
./scripts/check_gates.sh

# Audit all third-party Go module licenses (enforces permissive MIT/BSD/ISC/Apache-2.0 only)
./scripts/check_third_party_licenses.sh

# Build reproducible installers locally
VERSION=0.7.9 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.7.9 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.7.9 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## Architecture &amp; Isolation

Dive Makeup strictly separates its MyGo GPU interface from a **Zero-MyGo pure-Go core** (`CGO_ENABLED=0` across all 6 targets: `darwin/arm64`, `darwin/amd64`, `windows/amd64`, `windows/arm64`, `linux/amd64`, `linux/arm64`). Even if the UI were ever swapped or compromised, write privileges remain fenced behind OS-verified, HMAC-authenticated IPC and an isolated approval process.

<p align="center">
  <img src="./docs/assets/readme/en/architecture.svg" width="100%" alt="Dive Makeup multi-process defense-in-depth isolation architecture across dive-launcher, read-only dive UI, M1.5 SafetyBroker plane, and M2/M3 harness" />
</p>

| Binary | Responsibility | Hard Isolation Gate |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | Unified `.app` / MSIX / Linux entry point, mode orchestrator, `--mcp-stdio`, `--print-mcp-config`, `--doctor`, `--bench`, `--eval` | Zero-MyGo (Gate 1), zero Broker/Executor/Store/SQLite (Gate 2e) |
| `cmd/dive` | Native GPU Read-Only Tutor UI, Onboarding, 4-Tier Control Center, LiveBar Mode Switch, Whiteboard Overlay, Native Replay | ADR-0002/0004 allowlist, AST Gates 2b–2d + `uiclient-readonly`, zero write/store/direct-IPC |
| `cmd/dive-broker` | Sole login-session `SafetyBroker`, OS-peer + HMAC-SHA256 AF_UNIX IPC server, OS executor, `ActionJournal` undo, single-writer SQLite WAL | Zero-MyGo (Gate 1), fail-closed takeover monitor &amp; target verification, inherited stdin pipe bootstrap |
| `cmd/dive-approval` | Minimal persistent isolated interactive approval window (read-to-bottom + 350ms armed fresh pointer gesture only; keyboard activation blocked) | Zero DSL/UI/`uiclient`/launcher/Broker/Executor/Store (Gate 3) |
| `cmd/dive-supervisor` | Broker watchdog &amp; crash-recovery `InputLedger` key/button releaser (outside Windows Job Object) | Zero-MyGo (Gate 1) |
| `cmd/dive-runtime` | Dual-engine proposer (Realtime Tutor + Classic OpenAI/Anthropic-compat planner with L0–L3 Decision, AX/SoM grounding &amp; verifier) | Zero-MyGo (Gate 1), zero Broker/Executor/Store (Gate 2e) |
| `cmd/dive-mcp` | Official Go MCP SDK (`stdio` + loopback HTTP/SSE) server with Observe-First guard and `<15ms` preemptive stop | Zero-MyGo (Gate 1), zero Broker/Executor/Store (Gate 2e), stdout JSON-RPC only |

---

## QA, Fuzzing &amp; Real-OS E2E

Dive Makeup combines Go native fuzzing, golden protocol contract fixtures (`tests/fixtures/protocol_fixtures.jsonl`), **S01–S32** adversarial security tests, deterministic visual regression manifests, and real-OS desktop verification:

```bash
# Run Go native fuzzing across 6 core packages (dsl, ipc, domain, privacy, realtime/{qwen,gemini}, store)
make fuzz FUZZ_TIME=10s

# Run micro-benchmarks (DSL parser, HMAC IPC framing, coordinate transforms, 1080p self-pollution scans)
make bench

# Run offline visual test suite with fail-closed anti-omission manifest check (78/78 expected cases)
make visual-offline
```

For real-OS desktop verification (`pywinauto` UIA + click-through + broker force-kill recovery on Windows 11, `CGWindow`/`AXUIElement` + privacy adversarial checks on macOS, Ubuntu X11/Wayland tests, and independent `@midscene/computer` black-box AI UX exploration), see **[`qa/README.md`](qa/README.md)**.

---

## Roadmap

| Milestone | Status | Focus |
| :--- | :--- | :--- |
| **`v0.2` – `v0.5`** | Shipped | Multi-process isolation (`ADR-0001`–`0006`), M1 read-only Tutor &amp; M1.5 `SafetyBroker`, 4-tier Model Studio, 5-backend Local Engine, Doubao/Responses, MCP 2.0, Linux M4, and S01–S32 safety hardening |
| **`v0.6.0`** | Shipped | **Desktop Skills Ecosystem** (`dive.makeup/skills`, 13 signed Apache-2.0 visual packs, `SKILL.md` compat, Record a Skill) &amp; **Dual-Store Compliance / Packaging** (cloud AI consent gate, MAS 0-SPI &amp; Microsoft Store WACK 24/24) |
| **`v0.7.0`** | Shipped | **Floating Island (`260×44` + `368px` IslandSheet) &amp; 8-Row Quick Settings**, 4-step Onboarding &amp; 1+3 AI setup, 10-platform Key Registry, read-only CLI Bridges (`!mas && !msstore`), Audio RMS Mascot &amp; overlay motion, hardened 8-locale `dive-approval`, and **Issues #11 &amp; #12** fixes |
| **`v0.7.1` – `v0.7.2`** | Shipped | **Windows 11 true transparent Floating Island &amp; `44×44` MiniOrb compositing**, **Symmetric 2+2 Model Setup**, **10-platform OS Keychain Vault** + persistent loopback ports, **13 Desktop Skills in 8 UI languages**, broker-synced `460×280` approval (`MsgApprovalWindowBounds`), pre-probe `WDA_EXCLUDEFROMCAPTURE`, AB-BA deadlock elimination, 8-locale UAC/Polkit floor, zero-regex `RedactUserHomePath` &amp; standard `Apache-2.0` `LICENSE` |
| **`v0.7.3`** | Shipped | **Native Linux M1 read-only capture (Issue #14, Wayland Portal/PipeWire + X11 via `purego`, `CGO_ENABLED=0`; M1.5 Preview/Planned)**, **full-platform idle Mic auto-start**, `ProxyFromEnvironment` (OpenAI/Custom/Doubao), Hangul filler approval/workflow hardening, reasoning-model `max_tokens` headroom, UTF-8 BOM config tolerance, Gemini Live `mediaResolution`, GitHub update-check 403/429 fallback &amp; `cloudflare/circl v1.6.3` |
| **`v0.7.4`** | Shipped | **Logo-Echoing AI Action Cursor &amp; 270° Guidance Ring** (M1 Tutor/Skills ghost cursor + M1.5 real-time execution feedback), zero-plaintext `Typing` badge &amp; safe hotkey chips, 4-level motion intensity (`Follow system`/`Full`/`Subtle`/`Off`), bounded TTL clear &amp; 8-locale UI badges |
| **`v0.7.5`** | Shipped | **LiveBar Controlled Execution E2E** (`dive-runtime -stdin-bootstrap` + durable `MsgActionResult` approval continuation + Vendor Chat/VL fallback), **Qwen3.8-Omni-Flash-Realtime** nested `tools` schema + real `ApplyResultCh` overlay-commit ack + anti-hallucination prompts, `LocalLLMManager.CancelDownload` (`downloadGen` &amp; chunked progress), 8-locale offline sandboxes (zero 25px offset), pure-transparent macOS LiveBar &amp; QuickInput, and clickable Control Center mode pill |
| **`v0.7.6`** | Shipped | **Direct Builds Default to AI Auto-Operate** (`controlled_exec` + `ApprovalTierRelaxedSafe`; non-bypassable `SafetyBroker` hard floors; MAS strictly Read-Only), **One-Click Mode Switchers** (LiveBar/QuickInput badge, QuickSettings 3-segment switcher, Control Center card), **Automatic Execution Screenshots** (loopback or `&lt;provider&gt;:screen` consent; `ax_only` respected), **One-Click macOS Accessibility / Input Monitoring Prompts** (allowlisted IPC + instant retry), and **atomic `policyRevision` / fail-closed config / `--mcp-stdio` tier / `reconcileBrokerTier` / `ClassifyRemoteAIProviderID` hardening** |
| **`v0.7.8`** | Shipped | **10x Skydive Execution Engine** (Broker-audited `open_url`/`open_app` `&lt;100ms`, `actions[1..4]` micro-batches, Top-40 AX `element_id` index, multi-signal `PostVerifier`, no-change loop breaker, single-key vision defaults), **FluidCursor 2D Comet Motion** (`0ms` 270° ice-blue scan ring, `240–1050 px/s` trail fusion, 5 semantic shapes, calm takeover toast, experimental Windows Direct System FluidCursor), **Realtime Voice-to-Action** (Qwen Omni &amp; OpenAI Realtime `0ms` execution, `&lt;30ms` 8-locale stop-by-voice, clarification ask-back/resume, 1-click Whisper fallback, live timer), **Cross-Platform Hardening** (macOS `excludingApplications`, `UCKeyTranslate` AZERTY/QWERTZ/Dvorak, Windows dual-monitor focus wait, Linux pure-Go Wayland/X11 `zwlr_virtual_pointer_v1`/`zwp_virtual_keyboard_v1`/`RemoteDesktop`/`XTEST` + `evdev` guard) &amp; **`MITNC-1.0`** *(merges `v0.7.7`)* |
| **`v0.7.9`** | **Shipped (Current)** | **4-Mode Operation Safety** (`Full Auto` for VMs w/ physical-pointer guard, friction-free `AI Auto`, inline 4-mode switchers on Floating Bar Settings first screen &amp; `dive-approval`, 8-locale reactive UI), **60fps Mouse-Following AI Cursor Companion** (glowing arrow + 2D comet + live phase pill, `28ms` fast-step polling, `0%` idle load), **Windows 11 MSIX &amp; `--mcp-stdio` Pool Hardening (`#16`)** (handle-free `FindFirstFile` reparse-tag check, per-session SQLite/`InputLedger` dirs + `--data-dir`/`DIVE_DATA_DIR`, 1000Hz hook queue), **OpenCode Go Preset &amp; Reasoning-Model Compatibility (`#17`)** (`opencode.ai/inference/go/v1`, 5 presets + custom model, anonymous `x-opencode-session`, reasoning suppression &amp; `&lt;think&gt;` stripping, 2048-token / 45s, text + Top-40 AX fallback) &amp; **macOS Post-Approval Focus Recovery, Patch Tolerance &amp; Trackpad Hardening (`#18`)** (pre-RPC dismissal, `TargetRevision` bounce resilience, `240x108` RGB patch verify w/ 90ms settle, approval-dialog micro-drag exclusion) |
| **`v0.8` – `v0.9`** | Planned | Task-scoped encrypted context memory, **`Dive Runtime`** headless Go SDK for AI harnesses &amp; **`Dive Benchmark`** reproducible public evaluation suite |
| **`v1.0`** | Planned | Cross-platform stability certification, third-party security audit &amp; full store / package-manager distribution |

---

## Design Records &amp; Compliance

Dive Makeup is a **100% Clean-Room** implementation licensed under the **MIT + NO CLAUDE License (`MITNC-1.0` / `LicenseRef-MITNC-1.0`, Source-Available)** — granting MIT-style permissions to everyone except Anthropic, PBC and its affiliates, automated crawlers, and training pipelines — with zero AGPL, GPL, unlicensed, or proprietary code or assets. Historical releases **`v0.2.0`–`v0.7.6`** remain under their original **Apache-2.0** license; third-party dependencies retain their own licenses in [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md).

- [Desktop Skills Catalog (`dive.makeup/skills`)](https://dive.makeup/skills)
- [Privacy Policy (`dive.makeup/privacy`)](https://dive.makeup/privacy)
- [Support Center (`dive.makeup/support`)](https://dive.makeup/support)
- [Glacier Ceramic &amp; Liquid Glass Design Specification](docs/DESIGN.md)
- [Product Roadmap (`v0.7.9` – `v1.0`)](docs/ROADMAP.md)
- [ADR-0001: Architecture Baseline](docs/adr/0001-architecture-baseline.md)
- [ADR-0002: M1 Read-Only Boundaries](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003: M1.5 Controlled Execution &amp; SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004: Unified Multi-Process Launcher &amp; Read-Only RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [ADR-0005: M1.5 Optional Accessibility Grounding Boundaries](docs/adr/0005-m15-optional-accessibility-boundaries.md)
- [ADR-0006: Opt-In CLI Subscription Bridge Trust Boundary](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)
- [Clean-Room Provenance &amp; Compliance](docs/CLEANROOM.md)
- [Code Signing Policy (Apple Notary &amp; Windows Authenticode)](docs/CODE_SIGNING_POLICY.md)
- [Microsoft Store 7.20 Disclosure Draft](docs/compliance/ms-store-7.20-draft.md)
- [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE)

> **Trademark &amp; Independence Notice**: *Skydive* and *ChatGPT* are products/trademarks of OpenAI. **Dive Makeup** is an independent, clean-room `MITNC-1.0` source-available Skydive alternative and is not affiliated with, sponsored by, or endorsed by OpenAI.

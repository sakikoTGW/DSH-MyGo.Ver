# Product

<!-- impeccable:product-schema 1 -->

> Desktop UI changes follow [MyGo Arc](docs/mygo-arc.md) and [AGENTS.md](AGENTS.md). The poster format, artwork, screenshots and release evidence below describe the original campaign brief. Check the current build for product behavior, themes and release status.

## Platform

Windows desktop

## Stack

This task is a static 4:5 promotional poster. Its editable layout is HTML/CSS; an original hand-drawn display alphabet is rendered in the existing Blender tracing-table scene. The browser exports the 1080×1350 PNG and 2160×2700 master. No application framework.

## Users

Existing DeepSeek Harness users and developers who use AI agents and may want a Windows desktop workspace.

## Product Purpose

DSH-MyGo reimplements the DeepSeek Harness desktop interface for Windows in Go with MyGo and connects it to the DSH runtime. Conversations, traces, terminal/file workflows, and subagents are existing DSH capabilities; MyGo's contribution is the Windows desktop UI, runtime integration, and packaging—not inventing those workflows.

## Positioning

A Go/MyGo Windows desktop implementation of DSH: DSH provides the underlying workflows and runtime; MyGo provides their Windows desktop presentation and integration.

## Operating Context

The primary product target is Windows x64. Users work with existing DSH workflows—including conversations, traces, files, terminal, teams, and scheduled tasks—through MyGo's desktop interface. Do not frame those workflows or a single-window experience as newly created by MyGo.

## Capabilities and Constraints

- Existing DSH capabilities shown in this project include conversations and trajectories, terminal/file workflows, subagent teams, scheduled tasks, and DSH plugins. Do not describe them—or a single-window workflow—as features invented by MyGo.
- MyGo-specific work includes the Go/MyGo Windows desktop UI, DSH runtime integration, packaging, and Windows desktop integration.
- The desktop visual language follows DeepSeek Harness; its dark interface is inherited from that product. Promotional artwork may use a separate pale aluminum material language, but must not imply that the application's actual UI is white.
- Current Windows builds are unsigned verification builds. Do not imply code signing, security certification, or a published download URL.
- Do not claim speed, user counts, customer endorsements, or measured productivity gains without evidence.
- Other operating systems do not currently have a verified public release package.

## Brand Commitments

- Name: DSH-MyGo.
- Describe it accurately as a Go recreation / implementation of the DeepSeek Harness desktop experience; do not imply first-party endorsement.
- User-directed promotional voice: concise modern prose with poetic imagery; warm, restrained, and attractive, with a strong visual focal point. Imagery must resolve into actual product tasks rather than remain abstract decoration.
- User-directed material: matte, translucent-feeling white aluminum; soft rather than harsh. This is a poster art direction, not a change to the product UI.

## Non-negotiable Product Goals

These are the user's hard product targets. They are requirements, not a statement that the current build has already met every target:

1. Completely abandon Chromium; redraw DeepSeek Harness pixel-for-pixel in MyGo.
2. Directly support the existing ecosystem at the protocol layer.
3. Deliver stronger, more effective interaction expression and feedback.
4. Make the interfaces/API a superset of the official interfaces/API.

## Evidence on Hand

- Real product screenshots: `promo/assets/shot-session.png`, `promo/assets/shot-team.png`, `promo/assets/shot-schedule.png`, `promo/assets/shot-plugins.png`.
- The session screenshot shows an actual release-record workflow, including reading project notes, updating `release-note.md`, and a pending native-window check.
- No user testimonials, customer identities, public download URL, or performance benchmark supplied.

## Product Principles

- Keep the familiar DSH desktop experience recognizable.
- Show work as concrete actions and results.
- Make claims only where source, screenshot, or user-provided facts support them.
- Let the promotional material be expressive without misrepresenting the application.

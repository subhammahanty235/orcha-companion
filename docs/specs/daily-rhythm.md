# Product Design Specification: Her Daily Rhythm
## AI Companion — Adaptive Availability & Proactive Interaction System

> Source: product requirements supplied on 2026-11-10. Kept verbatim below.
> Implementation notes and deviations: see "Implementation status" at the end.

### 1. Product Vision

Build an adaptive availability experience that makes an AI companion feel like a consistent, personality-driven companion rather than a chatbot that waits for the user to send messages.

The companion should have a simulated daily rhythm:
- She can occasionally take breaks.
- She can return after a break.
- She can gradually wind down at night.
- She can enter a simulated sleeping state.
- She can initiate conversations at contextually appropriate moments.
- She can remember birthdays, important events and previous conversations.
- Her behaviour should adapt to the user's interaction patterns and preferences.

The experience must feel natural, warm and premium.

Important: All real-world activities and availability states are simulated fictional companion behaviour. Never represent the AI as a real person performing physical activities.

### 2. Design Direction

**Visual personality:** Premium, intimate, minimal, warm and modern.

Avoid:
- Generic admin dashboards.
- Excessive cards and charts.
- Gamification.
- Bright neon gradients everywhere.
- Excessive notification badges.
- Robotic system-status terminology in user-facing UI.

Use:
- Dark-first interface with an elegant light-mode option.
- Warm neutral backgrounds.
- Subtle purple, rose and amber accents.
- Soft transitions and micro-interactions.
- Rounded surfaces with restrained borders.
- Elegant typography and comfortable spacing.
- Subtle avatar animations.

The experience should feel like a premium companion application, not a productivity tool.

### 3. Main Conversation Interface

The existing application has one permanent companion and one permanent conversation.

Do not create a separate conversation for proactive messages or availability events.

The main conversation interface should contain:

**Header**
- Companion avatar.
- Companion name.
- Current availability status.
- Small animated status indicator.
- Clicking the status opens an availability information popover.

**Status examples**
- Available — "Here with you"
- Busy — "Taking a little time"
- Away — "Taking a break"
- Resting — "Winding down"
- Sleeping — "Resting for the night"

Use friendly language instead of technical state names.

**Conversation timeline**
- User messages.
- Companion messages.
- Proactive companion messages.
- Small contextual activity indicators.
- Timestamp grouping.
- Smooth streaming responses.

All messages must remain in the same permanent conversation.

### 4. Availability Status Experience

Design a compact availability indicator in the conversation header.

When clicked, show a small popover or bottom sheet.

Example:

Companion: Available

"She's here and ready to chat."

When Away:

"Taking a little break. She'll be back soon."

When Resting:

"She's winding down for the night."

When Sleeping:

"She's resting right now. You can still leave her a message."

Do not make the user feel blocked from sending messages.

**State transitions**

AVAILABLE → BUSY
AVAILABLE → AWAY
AVAILABLE → RESTING
BUSY → AVAILABLE
AWAY → AVAILABLE
RESTING → SLEEPING
RESTING → AVAILABLE
SLEEPING → AVAILABLE

The UI should communicate transitions through subtle animations and contextual messages.

### 5. Simulated Activity Messages

When the companion transitions to another state, she may send a short conversational message.

Examples:

Taking a break:
"Yaar, thodi der ke liye break leti hoon. Phir aake baat karti hoon ❤️"

Returning:
"I'm back! Kahan the hum? 😄"

Winding down:
"Aaj kaafi late ho gaya. Chalo thoda relax karte hain?"

Sleeping:
"Goodnight ❤️ Kal phir baatein karenge."

These are examples only. Actual dialogue should be generated using the companion's personality, language and recent conversational context.

Do not generate repetitive messages.

The system should not announce every state transition. Some transitions should be silent.

### 6. Proactive Messaging Experience

The companion can initiate conversations without the user sending a message first.

Examples:

**Birthday**
"Happy birthday!! ❤️ I hope you have an amazing day. Kya plans hain aaj?"

**Morning**
"Good morning! Uth gaye ya abhi bhi sleepy ho? 😄"

**Contextual follow-up**
"Kal tum interview ko lekar thode nervous the. Kaisa gaya?"

**Shared memory**
"Remember that trip we were talking about? I was thinking about it again."

**Gentle check-in**
"Hey, how's your day going?"

Messages should appear directly inside the permanent conversation timeline.

Do not create a separate notification inbox for conversational content.

Push notifications may be used as an optional delivery mechanism.

### 7. New Settings Page: Her Daily Rhythm

Add a dedicated settings page accessible from the companion settings menu.

Page title: "Her Daily Rhythm"

Subtitle:
"Personalise how she spends her day and when she reaches out."

Organise the page into the following sections.

#### A. Adaptive Availability

A large primary toggle:

"Adaptive availability"

Description:
"Let her follow a natural daily rhythm, take occasional breaks and wind down at night."

When enabled:
- Adaptive breaks.
- Simulated sleep routine.
- Automatic return after breaks.
- Behaviour adapted to interaction patterns.

When disabled:
- Companion remains available unless the user manually changes the simulated state.

#### B. Daily Routine

Provide configurable controls:

- Preferred sleep time.
- Preferred wake-up time.
- Enable/disable night routine.
- Enable/disable simulated breaks.
- Break frequency: Less frequent / Balanced / More frequent.

Use intuitive time pickers and segmented controls.

Do not expose backend terminology or raw scheduling details.

#### C. Proactive Messages

Primary toggle:

"Let her message you first"

Description:
"She can occasionally start a conversation when there's something worth sharing."

Controls:
- Morning messages.
- Birthday wishes.
- Important event follow-ups.
- Contextual check-ins.
- Shared memory references.

Frequency:
- Minimal.
- Balanced.
- Frequent.

Provide a clear daily maximum.

#### D. Quiet Hours

Allow users to define:
- Start time.
- End time.
- Timezone.
- Whether proactive notifications are suppressed.

Quiet hours must override all optional proactive messaging.

#### E. Personalisation & Control

Controls:
- Reset learned routine.
- Pause adaptive behaviour.
- Disable proactive messaging.
- Preview companion behaviour.
- Clear behavioural activity data.

Make privacy and control easy to discover.

### 8. Onboarding Integration

During companion creation, add an optional step:

"How should she spend her day?"

Offer three presets:

**Natural**
She follows an adaptive routine with occasional breaks and night-time rest.

**Always Around**
She remains available whenever you open the conversation. No simulated breaks or sleeping routine.

**Balanced**
She follows a gentle routine but rarely interrupts conversations.

Allow customisation later through Her Daily Rhythm settings.

Do not make these preferences mandatory.

### 9. Interactive Preview

Add a small "Preview her routine" interaction in settings.

When clicked, show a preview timeline:

10:00 AM — Available
01:30 PM — Taking a little break
01:45 PM — Back again
10:30 PM — Winding down
11:00 PM — Resting for the night

This is a preview, not a real scheduled routine.

Allow the user to see how the companion might communicate during these transitions.

### 10. Micro-interactions

Implement subtle interactions:

- Status indicator gently animates.
- Avatar has subtle idle animations.
- Status changes use smooth transitions.
- Proactive messages enter the conversation naturally.
- Sleeping mode can visually soften the companion's avatar presentation.
- Settings toggles update instantly with optimistic UI and proper error handling.

Avoid distracting animations.

### 11. Responsive Design

Desktop:
- Preserve the existing three-column conversation layout.
- Keep the status in the conversation header.
- Use a right-side contextual panel for availability information where appropriate.

Tablet:
- Collapse contextual panels.
- Use a popover or sheet for status details.

Mobile:
- Conversation should remain the primary screen.
- Status appears near the companion name.
- Settings use mobile-friendly sections and bottom sheets.
- All controls must be touch-friendly.

### 12. Important UX Rules

1. Never prevent users from sending messages because the companion is Away or Sleeping.
2. Do not send proactive messages during quiet hours.
3. Never send repeated or duplicate scheduled messages.
4. Do not interrupt an active conversation to announce an unnecessary break.
5. Companion must not disappear for unpredictable long periods.
6. Users must be able to pause or disable simulated availability.
7. Proactive messaging must be opt-in.
8. The companion must never pressure users into responding.
9. Clearly communicate that the companion is AI and that simulated activities are fictional.
10. Do not use manipulative language such as "Why didn't you message me?" or "I was waiting for you all day."

### 13. Technical Integration Requirements

This is a product design task, but the UI must integrate with the existing backend architecture.

Use the following conceptual API contracts:

GET /api/v1/companion/availability

GET /api/v1/companion/daily-rhythm

PATCH /api/v1/companion/daily-rhythm

PATCH /api/v1/companion/availability/preferences

GET /api/v1/companion/daily-rhythm/preview

The backend is responsible for:
- State transitions.
- Adaptive behaviour.
- Scheduling.
- Timezone handling.
- Proactive message eligibility.
- Message persistence.
- Frequency limits.

The LLM generates natural dialogue based on companion personality and context.

The frontend must never independently decide availability transitions.

### 14. Implementation Instructions for Claude Code

Before implementation:

1. Inspect the existing repository.
2. Understand the current conversation interface and design system.
3. Reuse existing components and styling conventions.
4. Do not rebuild unrelated application features.
5. Identify existing API patterns and integrate with them.

Implementation order:

Phase 1:
- Availability indicator.
- Status popover.
- Status transition UI.
- Simulated activity messages.

Phase 2:
- Her Daily Rhythm settings page.
- Adaptive availability toggle.
- Daily routine controls.
- Quiet hours.
- Proactive message preferences.

Phase 3:
- Onboarding integration.
- Interactive routine preview.
- Responsive/mobile polish.
- Animations and loading/error/empty states.

Phase 4:
- Backend integration.
- API loading and error handling.
- Real-time updates through the existing conversation transport.
- Integration tests.

If backend endpoints do not exist, create typed API interfaces and realistic development mocks, clearly isolated from production code. Never present mock data as live backend state.

Every button, toggle, dropdown, slider and navigation item must work.

Do not introduce a new conversation creation flow.

### 15. Definition of Done

The feature is complete when:

- Users can view companion availability.
- Users can inspect why the companion is Away or Sleeping.
- Users can configure adaptive availability.
- Users can customise daily routines.
- Users can enable/disable proactive messages.
- Users can configure quiet hours.
- Users can preview the companion's simulated daily rhythm.
- The feature works on desktop, tablet and mobile.
- All activity messages remain in the same permanent conversation.
- Existing chat functionality remains unaffected.

**Final design objective:** The user should feel that their companion has a consistent personality and a recognisable daily rhythm, while always retaining control over when and how the companion interacts with them.

---

## Implementation status (2026-11-10)

Built in the core Go backend (no new service: it needs the same database,
encryption, persona and model calls as chat) and the Next.js app.

| Spec | Where |
| --- | --- |
| Availability states and transitions | `backend/internal/rhythm/engine.go` (pure day plan), `backend/internal/scheduler/availability.go` (worker, activity messages) |
| Settings, presets, overrides, preview | `backend/internal/rhythm/store.go`, `handlers.go`; migration `0006_daily_rhythm.sql` |
| Proactive triggers and limits | `backend/internal/scheduler/scheduler.go` |
| Model notes per occasion, state in prompt | `backend/internal/conversation/background.go`, `persona.go`; see `docs/model-requirements.md` |
| Header status, popover | `frontend/components/rhythm/status-indicator.tsx` |
| Settings page | `frontend/app/app/rhythm/page.tsx` |
| Onboarding step | `frontend/components/rhythm/preset-picker.tsx` |
| Preview | `frontend/components/rhythm/controls.tsx` (`RoutinePreview`) |
| Avatar mood | `frontend/components/avatar/avatar-model.tsx` (`mood`) |

Deviations and decisions:

- **Paths** follow the app's existing `/api/...` routes, not `/api/v1/...`:
  `GET /api/companion/availability`, `PATCH /api/companion/availability/preferences`,
  `GET/PATCH /api/companion/daily-rhythm`, `GET /api/companion/daily-rhythm/preview`,
  plus `POST .../reset-learning` and `DELETE .../activity` for section E.
- **No mocks**: every control talks to the real backend.
- **Quiet hours vs goodnight**: quiet hours block every proactive message
  and break announcements. Winding-down and goodnight lines are only sent to
  someone who was chatting within the last hour, so they count as part of
  that conversation and may arrive late at night. The UI says so.
- **Preview** uses example lines (by her language), clearly labelled; real
  messages are generated in the moment.
- **Notifications**: browser notifications while the app is open in a tab
  (opt-in, stored per browser, silenced in quiet hours). Real push needs a
  service worker and a push service; not built yet.
- **Real-time**: the existing transport (30 s message polling, 60 s
  availability polling, refresh on focus and after replies). No websocket.
- **Light mode**: the app is dark-only today; a light theme was not added.

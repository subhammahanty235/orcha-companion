---
version: alpha
name: Apple Minimal
description: A crisp, premium, light-mode system with restrained color, generous type, and highly rounded controls.
colors:
  primary: "#0071e3"
  secondary: "#2997ff"
  tertiary: "#0066cc"
  neutral: "#1d1d1f"
  surface: "#ffffff"
  on-surface: "#1d1d1f"
  background: "#ffffff"
  border: "#e5e7eb"
  muted: "#f5f5f7"
  accent: "#0071e3"
  error: "#d92d20"
typography:
  headline-display:
    fontFamily: "SF Pro Text"
    fontSize: "56px"
    fontWeight: 700
    lineHeight: "67px"
    letterSpacing: "0px"
  headline-lg:
    fontFamily: "SF Pro Display"
    fontSize: "47px"
    fontWeight: 600
    lineHeight: "60px"
    letterSpacing: "-0.28px"
  headline-md:
    fontFamily: "SF Pro Display"
    fontSize: "40px"
    fontWeight: 600
    lineHeight: "44px"
    letterSpacing: "0px"
  headline-sm:
    fontFamily: "SF Pro Text"
    fontSize: "33px"
    fontWeight: 600
    lineHeight: "40px"
    letterSpacing: "0px"
  body-xl:
    fontFamily: "SF Pro Display"
    fontSize: "28px"
    fontWeight: 400
    lineHeight: "42px"
    letterSpacing: "0.196px"
  body-lg:
    fontFamily: "SF Pro Text"
    fontSize: "17px"
    fontWeight: 400
    lineHeight: "26px"
    letterSpacing: "0px"
  body-md:
    fontFamily: "SF Pro Text"
    fontSize: "16px"
    fontWeight: 400
    lineHeight: "24px"
    letterSpacing: "0px"
  body-sm:
    fontFamily: "SF Pro Text"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: "20px"
    letterSpacing: "0px"
  label-lg:
    fontFamily: "SF Pro Text"
    fontSize: "17px"
    fontWeight: 400
    lineHeight: "26px"
    letterSpacing: "0px"
  label-md:
    fontFamily: "SF Pro Text"
    fontSize: "15px"
    fontWeight: 400
    lineHeight: "22px"
    letterSpacing: "0px"
  label-sm:
    fontFamily: "SF Pro Text"
    fontSize: "13px"
    fontWeight: 400
    lineHeight: "18px"
    letterSpacing: "0px"
  nav-item:
    fontFamily: "SF Pro Text"
    fontSize: "12px"
    fontWeight: 400
    lineHeight: "16px"
    letterSpacing: "0px"
  caption:
    fontFamily: "SF Pro Text"
    fontSize: "12px"
    fontWeight: 400
    lineHeight: "16px"
    letterSpacing: "0px"
rounded:
  none: 0px
  sm: 4px
  md: 8px
  lg: 12px
  xl: 20px
  full: 9999px
spacing:
  xs: 8px
  sm: 16px
  md: 24px
  lg: 54px
  xl: 70px
  gutter: 24px
  section: 70px
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.surface}"
    typography: "{typography.body-lg}"
    rounded: "{rounded.full}"
    padding: "11px 21px"
    height: "44px"
  button-primary-hover:
    backgroundColor: "{colors.secondary}"
    textColor: "{colors.surface}"
    typography: "{typography.body-lg}"
    rounded: "{rounded.full}"
    padding: "11px 21px"
    height: "44px"
  button-secondary:
    backgroundColor: "transparent"
    textColor: "{colors.secondary}"
    typography: "{typography.body-lg}"
    rounded: "{rounded.full}"
    padding: "11px 21px"
    height: "44px"
  button-secondary-hover:
    backgroundColor: "transparent"
    textColor: "{colors.tertiary}"
    typography: "{typography.body-lg}"
    rounded: "{rounded.full}"
    padding: "11px 21px"
    height: "44px"
  button-link:
    backgroundColor: "transparent"
    textColor: "{colors.tertiary}"
    typography: "{typography.body-lg}"
    rounded: "{rounded.none}"
    padding: "0px"
  card:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.on-surface}"
    rounded: "{rounded.sm}"
    padding: "16px"
  input:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.on-surface}"
    typography: "{typography.body-md}"
    rounded: "{rounded.sm}"
    padding: "12px 16px"
  chip:
    backgroundColor: "{colors.muted}"
    textColor: "{colors.on-surface}"
    typography: "{typography.body-sm}"
    rounded: "{rounded.full}"
    padding: "8px 12px"
---

# Apple Minimal

## Overview
This system feels premium, calm, and highly controlled, with a strong bias toward clarity over decoration. It is built for a broad consumer audience, but the visual language assumes confidence: sparse chrome, strong imagery, and polished product presentation. The tone is professional and approachable, with spacious breathing room and a very light editorial quality.

## Colors
- **Primary (#0071e3):** The signature Apple blue used for the strongest calls to action, filled buttons, and key interactive emphasis.
- **Secondary (#2997ff):** A brighter interactive blue used for outlined buttons and secondary affordances.
- **Tertiary (#0066cc):** A deeper link blue used for text links and subtle emphasis.
- **Neutral / On-surface (#1d1d1f):** A near-black ink used for headlines, body text, nav items, and core UI contrast.
- **Surface / Background (#ffffff):** Clean white used as the default canvas for most sections and cards.
- **Border (#e5e7eb):** A very light neutral border for cards and structural separation when needed.
- **Muted (#f5f5f7):** A soft off-white utility tone for low-emphasis containers, chips, and gentle surfaces.
- **Error (#d92d20):** Reserved for validation and destructive states; it should remain rare and highly noticeable.

## Typography
Apple’s system combines SF Pro Text and SF Pro Display, with Display reserved for larger editorial headlines and Text used for interface copy and navigation. Headline weights are confident but not heavy: 600–700 gives prominence without feeling bulky, while body text stays regular for a clean, airy read. The visible hierarchy is compact and precise, with subtle negative tracking on larger headlines and no widespread uppercase treatment; labels and nav items remain sentence case and understated.

## Layout
The layout is built around wide, full-bleed sections with center-aligned content and generous whitespace rather than dense grids. Spacing follows a clear rhythm based on 8px increments, with larger jumps at 24px, 54px, and 70px for section separation and hero breathing room. Controls and text blocks should feel balanced and centered, with ample padding inside cards and around primary content so the page remains spacious even when visually busy.

## Elevation & Depth
Depth is minimal and mostly handled through contrast, not shadow. Surfaces are clean and flat, with borders used sparingly for definition; the strongest visual separation comes from tonal changes, image framing, and large color blocks. When shadow appears, it should be soft and restrained, never dramatic, so the interface keeps its crisp, product-first feel.

## Shapes
The shape language is soft and highly rounded, especially for pill buttons and chips. Interactive elements use `{rounded.full}` or very close to it, creating a friendly, modern profile that contrasts with the otherwise precise layout. Cards and content containers are only lightly rounded with `{rounded.sm}` to maintain structure without visual heaviness.

## Components
Buttons are the most expressive UI element and should follow Apple’s balanced, pill-shaped treatment. Use `button-primary` for the dominant action: solid `{colors.primary}` background, white text, 11px 21px padding, and a 44px height. Use `button-secondary` for lower-emphasis actions: transparent background, `{colors.secondary}` text, and a 1px outline feel. Use `button-link` only for tertiary navigation or inline actions, keeping it visually lightweight and text-first. Hover states should slightly shift the blue tone, not add shadows or motion-heavy effects.

Cards should be quiet, white, and structurally simple, matching `card` with a subtle border and 16px padding. Avoid heavy drop shadows; if separation is needed, rely on borders and surrounding whitespace. Inputs should use the same restrained card-like language: white background, soft border, medium body text, and rounded corners that feel approachable but not exaggerated.

Chips and compact tags should be pill-shaped, low contrast, and neutral by default. They work best with muted backgrounds and small type, keeping emphasis on content rather than chrome. Navigation items, utility links, and product labels should remain understated, using the body and label scale rather than custom decorative treatments.

## Do's and Don'ts
- Do keep the interface spacious and uncluttered, with clear center alignment for hero content.
- Do use SF Pro Display for large editorial headlines and SF Pro Text for UI copy and controls.
- Do keep buttons pill-shaped and clean, with minimal decoration and no heavy shadows.
- Do favor solid white surfaces, faint borders, and subtle tonal separation over layered elevation.
- Don't introduce ornate gradients, colorful shadows, or decorative borders that compete with product imagery.
- Don't use sharp corners on primary actions; the rounded pill feel is part of the brand.
- Don't over-weight body copy or compress spacing too tightly; the system should feel airy and premium.
- Don't turn links or secondary actions into loud buttons unless they are truly primary.
"use client";

// A procedural anime / manhwa-style companion: cel shading with ink outlines,
// hand-painted canvas eyes and lips mapped onto the face, and hair built from
// individual tapered strands. Every appearance option updates it live.
// Replace it with a real asset by setting appearance.model_url.

import { Outlines } from "@react-three/drei";
import { useFrame } from "@react-three/fiber";
import { useCallback, useMemo, useRef } from "react";
import * as THREE from "three";
import type { Appearance, Bangs, Face, Hairstyle, Outfit } from "@/types";

type Props = { appearance: Appearance; animate?: boolean; followPointer?: boolean };
type V3 = [number, number, number];
type Anchor = { pos: V3; quat: [number, number, number, number] };

const HEAD_Y = 1.57;
const R = 0.2; // head radius before face-shape scaling
const LINE = 0.003; // outline thickness (world units)
const BODY_TURN = 0.26; // 3/4 pose: body turned, face towards the viewer

// ------------------------------------------------------------- utils

function shade(hex: string, amount: number) {
  const c = new THREE.Color(hex);
  const hsl = { h: 0, s: 0, l: 0 };
  c.getHSL(hsl);
  c.setHSL(hsl.h, hsl.s, THREE.MathUtils.clamp(hsl.l + amount, 0, 1));
  return `#${c.getHexString()}`;
}

function mix(a: string, b: string, t: number) {
  return `#${new THREE.Color(a).lerp(new THREE.Color(b), t).getHexString()}`;
}

/** Three-band ramp for cel shading. */
function useToonRamp(bands: [number, number, number] = [110, 190, 255]) {
  const [a, b, c] = bands;
  return useMemo(() => {
    const t = new THREE.DataTexture(new Uint8Array([a, b, c]), 3, 1, THREE.RedFormat);
    t.minFilter = t.magFilter = THREE.NearestFilter;
    t.generateMipmaps = false;
    t.needsUpdate = true;
    return t;
  }, [a, b, c]);
}

function canvasTexture(w: number, h: number, draw: (ctx: CanvasRenderingContext2D) => void) {
  const c = document.createElement("canvas");
  c.width = w;
  c.height = h;
  const ctx = c.getContext("2d")!;
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  draw(ctx);
  const t = new THREE.CanvasTexture(c);
  t.colorSpace = THREE.SRGBColorSpace;
  t.anisotropy = 4;
  return t;
}

// ------------------------------------------------------------- head & face

// Face outline below the eyes follows half-width = cos(pi/2 * u^shape), with
// u = depth below the eye line. Higher shape = fuller cheeks and rounder chin.
const FACE: Record<Face, { scale: V3; shape: number; chin: number }> = {
  soft: { scale: [0.96, 1.0, 0.94], shape: 1.75, chin: 0.16 },
  oval: { scale: [0.94, 1.04, 0.93], shape: 1.55, chin: 0.18 },
  heart: { scale: [0.98, 1.0, 0.94], shape: 1.35, chin: 0.2 },
  angular: { scale: [0.97, 1.0, 0.92], shape: 2.0, chin: 0.14 },
};

/**
 * Shapes a point of the base sphere into the face. Used for the head and for
 * the painted eye patches, so the eyes always sit exactly on the skin.
 */
function makeDeform(face: Face) {
  const { scale, shape, chin } = FACE[face];
  return (v: THREE.Vector3) => {
    if (v.y < 0) {
      const u = Math.min(-v.y / R, 1);
      const sphere = Math.sqrt(Math.max(1 - u * u, 1e-6));
      const f = Math.min(1, Math.cos((Math.PI / 2) * Math.pow(u, shape)) / sphere);
      v.x *= f;
      if (v.z > 0) {
        // The front keeps its depth so the chin stays forward in profile.
        v.z += chin * R * u * u * (v.z / R);
      } else {
        // Behind the face the jaw tucks in towards the neck: a jawline, not a ball.
        v.z *= 1 - (1 - f) * 0.85;
      }
      if (u > 0.55 && v.z < 0.06) {
        // Lift the underside so the jaw runs diagonally from chin to ear.
        const k = (u - 0.55) / 0.45;
        v.y += k * k * 0.22 * R * Math.min(1, (0.06 - v.z) / 0.2);
      }
    }
    if (v.z > 0) {
      // Profile detail: a small anime nose (bridge to tip) and a hint of lips.
      const front = v.z / R;
      const nx = v.x / 0.013;
      const ny = (v.y + 0.064) / 0.024;
      const bridge = Math.exp(-((v.x / 0.009) ** 2)) * THREE.MathUtils.smoothstep(v.y, -0.07, -0.02) * (1 - THREE.MathUtils.smoothstep(v.y, -0.02, 0.0)) * 0.006;
      v.z += (Math.exp(-(nx * nx + ny * ny)) * 0.021 + bridge) * front;
      const lx = v.x / 0.024;
      const ly = (v.y + 0.127) / 0.011;
      v.z += Math.exp(-(lx * lx + ly * ly)) * 0.0045 * front;
    }
    return v.set(v.x * scale[0], v.y * scale[1], v.z * scale[2]);
  };
}

function deformed(geo: THREE.BufferGeometry, face: Face) {
  const deform = makeDeform(face);
  const p = geo.attributes.position;
  const v = new THREE.Vector3();
  for (let i = 0; i < p.count; i++) {
    deform(v.fromBufferAttribute(p, i));
    p.setXYZ(i, v.x, v.y, v.z);
  }
  geo.computeVertexNormals();
  return geo;
}

function useHeadGeometry(face: Face) {
  return useMemo(() => deformed(new THREE.SphereGeometry(R, 160, 120), face), [face]);
}

/** Points on the face (found by casting rays from the front) for decals. */
function useFaceAnchors(geo: THREE.BufferGeometry) {
  return useMemo(() => {
    const mesh = new THREE.Mesh(geo);
    const ray = new THREE.Raycaster();
    const at = (x: number, y: number, lift = 0.0015): Anchor => {
      ray.set(new THREE.Vector3(x, y, 1), new THREE.Vector3(0, 0, -1));
      const hit = ray.intersectObject(mesh)[0];
      const n = hit?.face?.normal.clone() ?? new THREE.Vector3(0, 0, 1);
      const pos = (hit?.point ?? new THREE.Vector3(x, y, R)).clone().addScaledVector(n, lift);
      const quat = new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 0, 1), n);
      return { pos: pos.toArray() as V3, quat: quat.toArray() as Anchor["quat"] };
    };
    return {
      mouth: at(0, -0.128),
      nose: at(0, -0.072),
      cheekL: at(-0.098, -0.072),
      cheekR: at(0.098, -0.072),
      mole: at(0.088, -0.062),
    };
  }, [geo]);
}

// Eyes are painted on a patch of sphere deformed exactly like the head, so
// they sit on the surface.
const EYE_SPAN = 0.74;
const EYE_YAW = 0.35;
const EYE_PITCH = Math.PI / 2 + 0.1;

/** A mature almond-shaped anime eye. Drawn for the viewer's right eye; flip mirrors it. */
type EyeKind = "open" | "closed" | "happy";

function drawEye(ctx: CanvasRenderingContext2D, iris: string, brow: string, flip: boolean, kind: EyeKind) {
  const S = 256;
  ctx.clearRect(0, 0, S, S);
  ctx.save();
  if (flip) {
    ctx.translate(S, 0);
    ctx.scale(-1, 1);
  }
  // Brow: slim, tapered, gently angled.
  ctx.fillStyle = brow;
  ctx.beginPath();
  ctx.moveTo(66, 66);
  ctx.quadraticCurveTo(128, 34, 206, 42);
  ctx.quadraticCurveTo(210, 47, 202, 49);
  ctx.quadraticCurveTo(132, 46, 70, 72);
  ctx.closePath();
  ctx.fill();

  const lash = "#1f1416";
  if (kind !== "open") {
    ctx.strokeStyle = lash;
    ctx.lineWidth = 8;
    ctx.beginPath();
    if (kind === "happy") {
      // Smiling eyes: a soft upward arch with a little lash flick.
      ctx.moveTo(64, 160);
      ctx.quadraticCurveTo(138, 96, 212, 142);
      ctx.stroke();
      ctx.lineWidth = 3;
      ctx.beginPath();
      ctx.moveTo(206, 136);
      ctx.lineTo(224, 128);
      ctx.stroke();
    } else {
      ctx.moveTo(58, 150);
      ctx.quadraticCurveTo(135, 184, 214, 132);
      ctx.stroke();
    }
    ctx.restore();
    return;
  }

  // Double-eyelid crease.
  ctx.strokeStyle = "rgba(130,70,72,0.5)";
  ctx.lineWidth = 3;
  ctx.beginPath();
  ctx.moveTo(78, 116);
  ctx.bezierCurveTo(100, 84, 170, 74, 210, 100);
  ctx.stroke();

  // Almond opening: inner corner lower, outer corner lifted.
  const upper = (p: Path2D | CanvasRenderingContext2D) => {
    p.moveTo(58, 152);
    p.bezierCurveTo(82, 106, 162, 90, 214, 118);
  };
  const lid = new Path2D();
  upper(lid);
  lid.bezierCurveTo(202, 166, 162, 194, 118, 192);
  lid.bezierCurveTo(88, 190, 66, 176, 58, 152);

  ctx.save();
  ctx.clip(lid);
  const white = ctx.createLinearGradient(0, 96, 0, 196);
  white.addColorStop(0, "#d9cfd8");
  white.addColorStop(0.4, "#fdfafa");
  ctx.fillStyle = white;
  ctx.fillRect(0, 0, S, S);
  // Iris, tucked under the upper lid.
  const g = ctx.createLinearGradient(0, 100, 0, 198);
  g.addColorStop(0, shade(iris, -0.42));
  g.addColorStop(0.5, iris);
  g.addColorStop(1, shade(iris, 0.26));
  ctx.fillStyle = g;
  ctx.beginPath();
  ctx.ellipse(136, 150, 45, 50, 0, 0, Math.PI * 2);
  ctx.fill();
  // Fine radial detail.
  ctx.strokeStyle = shade(iris, 0.22);
  ctx.globalAlpha = 0.35;
  ctx.lineWidth = 2;
  for (let k = 0; k < 9; k++) {
    const a = 0.25 + (k / 8) * (Math.PI - 0.5);
    ctx.beginPath();
    ctx.moveTo(136 + Math.cos(a) * 22, 150 + Math.sin(a) * 24);
    ctx.lineTo(136 + Math.cos(a) * 40, 150 + Math.sin(a) * 44);
    ctx.stroke();
  }
  ctx.globalAlpha = 1;
  ctx.strokeStyle = shade(iris, -0.5);
  ctx.lineWidth = 4;
  ctx.beginPath();
  ctx.ellipse(136, 150, 45, 50, 0, 0, Math.PI * 2);
  ctx.stroke();
  ctx.fillStyle = shade(iris, -0.6);
  ctx.beginPath();
  ctx.ellipse(136, 146, 17, 20, 0, 0, Math.PI * 2);
  ctx.fill();
  // Upper-lid shadow.
  const sh = ctx.createLinearGradient(0, 96, 0, 140);
  sh.addColorStop(0, "rgba(35,18,28,0.6)");
  sh.addColorStop(1, "rgba(35,18,28,0)");
  ctx.fillStyle = sh;
  ctx.fillRect(0, 0, S, 145);
  // Highlights.
  ctx.fillStyle = "#ffffff";
  ctx.beginPath();
  ctx.arc(156, 130, 10, 0, Math.PI * 2);
  ctx.fill();
  ctx.globalAlpha = 0.9;
  ctx.beginPath();
  ctx.arc(120, 172, 4.5, 0, Math.PI * 2);
  ctx.fill();
  ctx.globalAlpha = 1;
  ctx.restore();

  // Upper lash line, a lifted outer wing and a few lashes.
  ctx.strokeStyle = lash;
  ctx.fillStyle = lash;
  ctx.lineWidth = 9;
  ctx.beginPath();
  upper(ctx);
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(198, 108);
  ctx.quadraticCurveTo(222, 104, 240, 94);
  ctx.lineTo(214, 126);
  ctx.closePath();
  ctx.fill();
  ctx.lineWidth = 3;
  for (const [x1, y1, x2, y2] of [[206, 110, 226, 90], [192, 103, 206, 84], [176, 98, 186, 82]]) {
    ctx.beginPath();
    ctx.moveTo(x1, y1);
    ctx.lineTo(x2, y2);
    ctx.stroke();
  }
  // Soft lower lash line on the outer side.
  ctx.strokeStyle = "rgba(90,52,52,0.55)";
  ctx.lineWidth = 2.5;
  ctx.beginPath();
  ctx.moveTo(212, 126);
  ctx.bezierCurveTo(202, 166, 162, 194, 120, 192);
  ctx.stroke();
  // Inner corner.
  ctx.fillStyle = "rgba(225,140,145,0.7)";
  ctx.beginPath();
  ctx.arc(63, 152, 4, 0, Math.PI * 2);
  ctx.fill();
  ctx.restore();
}

export type Expression = {
  eyeL: EyeKind;
  eyeR: EyeKind;
  mouth: "soft" | "smile" | "happy";
  blush: number;
};

function Eyes({ iris, brow, face, expr }: { iris: string; brow: string; face: Face; expr: React.RefObject<Expression> }) {
  const patches = useMemo(
    () =>
      ([-1, 1] as const).map((s) =>
        deformed(new THREE.SphereGeometry(R * 1.004, 28, 28, Math.PI / 2 + s * EYE_YAW - EYE_SPAN / 2, EYE_SPAN, EYE_PITCH - EYE_SPAN / 2, EYE_SPAN), face),
      ),
    [face],
  );
  const tex = useMemo(() => {
    const make = (flip: boolean) =>
      ({
        open: canvasTexture(256, 256, (c) => drawEye(c, iris, brow, flip, "open")),
        closed: canvasTexture(256, 256, (c) => drawEye(c, iris, brow, flip, "closed")),
        happy: canvasTexture(256, 256, (c) => drawEye(c, iris, brow, flip, "happy")),
      }) satisfies Record<EyeKind, THREE.Texture>;
    return { left: make(true), right: make(false) };
  }, [iris, brow]);
  const left = useRef<THREE.MeshBasicMaterial>(null);
  const right = useRef<THREE.MeshBasicMaterial>(null);
  useFrame(() => {
    if (left.current) left.current.map = tex.left[expr.current.eyeL];
    if (right.current) right.current.map = tex.right[expr.current.eyeR];
  });
  return (
    <>
      {([-1, 1] as const).map((s) => (
        // phi = pi/2 is the front of the sphere; larger phi is the viewer's right.
        <mesh key={s} geometry={patches[s < 0 ? 0 : 1]} renderOrder={2}>
          <meshBasicMaterial ref={s < 0 ? left : right} map={s < 0 ? tex.left.open : tex.right.open} transparent depthWrite={false} polygonOffset polygonOffsetFactor={-2} />
        </mesh>
      ))}
    </>
  );
}

function Decal({ anchor, size, texture, opacity = 1, matRef }: { anchor: Anchor; size: [number, number]; texture: THREE.Texture; opacity?: number; matRef?: React.Ref<THREE.MeshBasicMaterial> }) {
  return (
    <mesh position={anchor.pos} quaternion={anchor.quat} renderOrder={2}>
      <planeGeometry args={size} />
      <meshBasicMaterial ref={matRef} map={texture} transparent opacity={opacity} depthWrite={false} polygonOffset polygonOffsetFactor={-2} />
    </mesh>
  );
}

function FaceDetails({ geo, skin, mole, expr }: { geo: THREE.BufferGeometry; skin: string; mole: boolean; expr: React.RefObject<Expression> }) {
  const a = useFaceAnchors(geo);
  const tex = useMemo(() => {
    const lip = mix(skin, "#d04a62", 0.72);
    return {
      lips: canvasTexture(128, 64, (c) => {
        // Upper lip with a soft cupid's bow.
        c.fillStyle = shade(lip, -0.06);
        c.beginPath();
        c.moveTo(30, 30);
        c.bezierCurveTo(42, 26, 52, 18, 60, 22);
        c.quadraticCurveTo(64, 24, 68, 22);
        c.bezierCurveTo(76, 18, 86, 26, 98, 30);
        c.bezierCurveTo(80, 33, 48, 33, 30, 30);
        c.fill();
        // Fuller lower lip.
        c.fillStyle = lip;
        c.beginPath();
        c.moveTo(34, 31);
        c.bezierCurveTo(50, 50, 78, 50, 94, 31);
        c.bezierCurveTo(76, 34, 52, 34, 34, 31);
        c.fill();
        c.strokeStyle = shade(lip, -0.32);
        c.lineWidth = 2.5;
        c.beginPath();
        c.moveTo(30, 30);
        c.bezierCurveTo(50, 34, 78, 34, 98, 30);
        c.stroke();
        // Gloss.
        c.fillStyle = "rgba(255,255,255,0.6)";
        c.beginPath();
        c.ellipse(70, 40, 9, 3, -0.1, 0, Math.PI * 2);
        c.fill();
      }),
      smile: canvasTexture(128, 64, (c) => {
        // Closed smile: corners lifted, lips pressed softly.
        c.fillStyle = shade(lip, -0.04);
        c.beginPath();
        c.moveTo(26, 24);
        c.quadraticCurveTo(64, 34, 102, 24);
        c.quadraticCurveTo(64, 50, 26, 24);
        c.fill();
        c.strokeStyle = shade(lip, -0.34);
        c.lineWidth = 2.8;
        c.beginPath();
        c.moveTo(24, 22);
        c.quadraticCurveTo(64, 38, 104, 22);
        c.stroke();
        c.fillStyle = "rgba(255,255,255,0.55)";
        c.beginPath();
        c.ellipse(70, 39, 8, 2.6, -0.1, 0, Math.PI * 2);
        c.fill();
      }),
      happy: canvasTexture(128, 64, (c) => {
        // Open, happy smile.
        c.fillStyle = "#8f3442";
        c.beginPath();
        c.moveTo(32, 20);
        c.quadraticCurveTo(64, 26, 96, 20);
        c.quadraticCurveTo(64, 62, 32, 20);
        c.fill();
        c.fillStyle = "#f4f0ee";
        c.beginPath();
        c.moveTo(38, 22);
        c.quadraticCurveTo(64, 27, 90, 22);
        c.quadraticCurveTo(64, 32, 38, 22);
        c.fill();
        c.fillStyle = "#e57d8c";
        c.beginPath();
        c.ellipse(64, 42, 13, 7, 0, 0, Math.PI * 2);
        c.fill();
        c.strokeStyle = shade(lip, -0.36);
        c.lineWidth = 2.6;
        c.beginPath();
        c.moveTo(30, 19);
        c.quadraticCurveTo(64, 26, 98, 19);
        c.quadraticCurveTo(64, 64, 30, 19);
        c.stroke();
      }),
      nose: canvasTexture(48, 48, (c) => {
        c.strokeStyle = shade(skin, -0.24);
        c.lineWidth = 2.6;
        c.beginPath();
        c.moveTo(19, 31);
        c.quadraticCurveTo(25, 35, 30, 30);
        c.stroke();
        c.strokeStyle = `${shade(skin, -0.2)}55`;
        c.lineWidth = 2;
        c.beginPath();
        c.moveTo(29, 8);
        c.lineTo(30, 26);
        c.stroke();
      }),
      blush: canvasTexture(128, 64, (c) => {
        const g = c.createRadialGradient(64, 32, 2, 64, 32, 48);
        g.addColorStop(0, "rgba(255,125,140,0.5)");
        g.addColorStop(1, "rgba(255,125,140,0)");
        c.fillStyle = g;
        c.fillRect(0, 0, 128, 64);
      }),
      mole: canvasTexture(16, 16, (c) => {
        c.fillStyle = "#3a2422";
        c.beginPath();
        c.arc(8, 8, 5, 0, Math.PI * 2);
        c.fill();
      }),
    };
  }, [skin]);
  const mouth = useRef<THREE.MeshBasicMaterial>(null);
  const blushL = useRef<THREE.MeshBasicMaterial>(null);
  const blushR = useRef<THREE.MeshBasicMaterial>(null);
  useFrame((_, delta) => {
    const e = expr.current;
    if (mouth.current) mouth.current.map = e.mouth === "soft" ? tex.lips : tex[e.mouth];
    for (const m of [blushL.current, blushR.current]) if (m) m.opacity = THREE.MathUtils.damp(m.opacity, e.blush, 4, delta);
  });
  return (
    <>
      <Decal anchor={a.mouth} size={[0.06, 0.03]} texture={tex.lips} matRef={mouth} />
      <Decal anchor={a.nose} size={[0.022, 0.022]} texture={tex.nose} />
      <Decal anchor={a.cheekL} size={[0.075, 0.038]} texture={tex.blush} opacity={0.8} matRef={blushL} />
      <Decal anchor={a.cheekR} size={[0.075, 0.038]} texture={tex.blush} opacity={0.8} matRef={blushR} />
      {mole && <Decal anchor={a.mole} size={[0.0055, 0.0055]} texture={tex.mole} />}
    </>
  );
}

// ------------------------------------------------------------- hair strands

/**
 * A tapered, flattened tube along points: wide across the head surface, thin
 * along its normal, pointed at the tip, like an illustrated lock of hair.
 */
function strandGeometry(points: THREE.Vector3[], halfWidth: number, halfThick: number, center = new THREE.Vector3(0, -0.02, 0)) {
  const curve = new THREE.CatmullRomCurve3(points, false, "catmullrom", 0.5);
  const seg = 32;
  const radial = 8;
  const pos: number[] = [];
  const idx: number[] = [];
  const n = new THREE.Vector3();
  const b = new THREE.Vector3();
  for (let i = 0; i <= seg; i++) {
    const t = i / seg;
    const p = curve.getPoint(t);
    const T = curve.getTangent(t).normalize();
    n.copy(p).sub(center);
    n.addScaledVector(T, -n.dot(T));
    if (n.lengthSq() < 1e-8) n.set(0, 0, 1);
    n.normalize();
    b.crossVectors(T, n).normalize();
    const taper = t < 0.12 ? 0.75 + 0.25 * (t / 0.12) : 1 - 0.97 * THREE.MathUtils.smoothstep(t, 0.45, 1);
    const w = halfWidth * taper;
    const h = halfThick * Math.max(taper, 0.35);
    for (let j = 0; j < radial; j++) {
      const a = (j / radial) * Math.PI * 2;
      const cw = Math.cos(a) * w;
      const sh = Math.sin(a) * h;
      pos.push(p.x + b.x * cw + n.x * sh, p.y + b.y * cw + n.y * sh, p.z + b.z * cw + n.z * sh);
    }
  }
  for (let i = 0; i < seg; i++) {
    for (let j = 0; j < radial; j++) {
      const a = i * radial + j;
      const b2 = i * radial + ((j + 1) % radial);
      const c = (i + 1) * radial + j;
      const d = (i + 1) * radial + ((j + 1) % radial);
      idx.push(a, c, b2, b2, c, d);
    }
  }
  const g = new THREE.BufferGeometry();
  g.setAttribute("position", new THREE.Float32BufferAttribute(pos, 3));
  g.setIndex(idx);
  g.computeVertexNormals();
  return g;
}

type Strand = { pts: THREE.Vector3[]; w: number; h: number; wisp?: boolean };

const LONG: Hairstyle[] = ["long_straight", "long_wavy", "curly"];

/** Builds every strand for a hairstyle and fringe, following the face scale. */
function buildHair(style: Hairstyle, bangs: Bangs, s: V3): Strand[] {
  // A point on a shell around the head: alpha around (0 = front, + = viewer's right), theta down from the top.
  const P = (alpha: number, theta: number, r: number) =>
    new THREE.Vector3(r * Math.sin(theta) * Math.sin(alpha) * s[0], r * Math.cos(theta) * s[1], r * Math.sin(theta) * Math.cos(alpha) * s[2]);
  const V = (x: number, y: number, z: number) => new THREE.Vector3(x * s[0], y, z);
  const strands: Strand[] = [];
  const wave = style === "long_wavy" ? 0.022 : style === "curly" ? 0.034 : 0;

  // --- Fringe
  const sweep = (part: number, ends: number[], depth: number) => {
    ends.forEach((end, k) => {
      const t0 = 0.08 + k * 0.03;
      strands.push({
        pts: [P(part, t0, 0.213), P(part + (end - part) * 0.35, 0.62 + k * 0.07, 0.225), P(part + (end - part) * 0.75, 1.05 + k * 0.04, 0.231), P(end, depth + k * 0.04, 0.236)],
        w: 0.05,
        h: 0.012,
      });
    });
  };
  if (bangs === "blunt") {
    const alphas = [-1.02, -0.76, -0.5, -0.25, 0, 0.25, 0.5, 0.76, 1.02];
    const ends = [1.6, 1.47, 1.38, 1.44, 1.35, 1.44, 1.38, 1.47, 1.6];
    alphas.forEach((a, i) =>
      strands.push({ pts: [P(a * 0.25, 0.06, 0.212), P(a * 0.55, 0.45, 0.222), P(a * 0.85, 0.9, 0.228), P(a, ends[i] - 0.15, 0.229), P(a * 1.04, ends[i], 0.226)], w: 0.034, h: 0.009 }),
    );
  } else if (bangs === "curtain") {
    sweep(0, [0.62, 0.85, 1.1, 1.35], 1.3);
    sweep(0, [-0.62, -0.85, -1.1, -1.35], 1.3);
  } else {
    // Side part: a deep sweep to the viewer's right, a short one to the left.
    const part = -0.34;
    sweep(part, [0.2, 0.42, 0.64, 0.86, 1.08, 1.3, 1.5], 1.22);
    sweep(part, [-0.62, -0.84, -1.06, -1.3], 1.2);
    // One long lock that crosses the forehead and frames the cheek.
    strands.push({ pts: [P(part, 0.1, 0.214), P(0.08, 0.72, 0.227), P(0.52, 1.24, 0.234), P(0.9, 1.62, 0.236), V(0.205, -0.12, 0.09), V(0.215 + wave, -0.3, 0.08)], w: 0.034, h: 0.011 });
  }

  // --- Side locks in front of the ears
  const sideLen: Record<Hairstyle, number> = { long_straight: 0.46, long_wavy: 0.46, curly: 0.36, bob: 0.17, ponytail: 0.28, bun: 0.26, pixie: 0.04 };
  for (const side of [-1, 1]) {
    const len = sideLen[style];
    const pts = [P(side * 1.05, 0.3, 0.216), P(side * 1.28, 0.9, 0.229), P(side * 1.38, 1.4, 0.236)];
    for (let k = 1; k <= 4; k++) pts.push(V(side * (0.2 + Math.sin(k * 2.1) * wave + k * 0.006), -0.04 - (len * k) / 4, 0.06 - k * 0.005));
    strands.push({ pts, w: 0.032, h: 0.012 });
  }

  // --- Back hair
  const backLen: Partial<Record<Hairstyle, number>> = { long_straight: 0.74, long_wavy: 0.76, curly: 0.5, bob: 0.17, pixie: 0 };
  const L = backLen[style];
  if (L !== undefined) {
    const long = LONG.includes(style);
    const n = long ? 15 : 11;
    const span = Math.PI * 2 - 2.6;
    const flare = style === "curly" ? 0.1 : style === "long_wavy" ? 0.075 : 0.04;
    for (let k = 0; k < n; k++) {
      const a = Math.PI - span / 2 + (span * k) / (n - 1);
      const pts = [P(a, 0.25, 0.214), P(a, 0.8, 0.229), P(a, 1.4, 0.238)];
      if (style === "pixie") {
        pts.push(P(a, 1.75, 0.222));
      } else {
        for (let j = 1; j <= 6; j++) {
          const t = j / 6;
          let rho = 0.218 + flare * Math.sin(Math.min(t * 1.5, 1) * Math.PI * 0.5) + Math.sin(t * 10 + k * 1.3) * wave;
          if (style === "bob" && j === 6) rho -= 0.03;
          pts.push(new THREE.Vector3(rho * Math.sin(a) * 1.06, -0.03 - L * t, rho * Math.cos(a) * 0.88 - 0.02));
        }
      }
      strands.push({ pts, w: long ? 0.058 : 0.05, h: 0.018 });
    }
  }

  if (LONG.includes(style)) {
    // Locks falling over the viewer-right shoulder onto the chest.
    for (let k = 0; k < 3; k++) {
      const x = 0.17 + k * 0.03;
      strands.push({
        pts: [P(1.45 + k * 0.12, 1.2, 0.236), V(x + 0.02, -0.1, 0.05 - k * 0.02), V(x + 0.03 + wave, -0.26, 0.11 - k * 0.02), V(x + 0.01 - wave, -0.44, 0.13 - k * 0.02), V(x + 0.02 + wave, -0.6, 0.12 - k * 0.02)],
        w: 0.04,
        h: 0.014,
      });
    }
    // Flyaway wisps for an illustrated feel.
    const wisps: [number, number, number][][] = [
      [[-0.22, 0.02, -0.06], [-0.3, -0.16, -0.04], [-0.32, -0.38, 0.0], [-0.28, -0.56, 0.02]],
      [[0.22, -0.02, -0.05], [0.31, -0.2, -0.02], [0.34, -0.42, 0.02]],
      [[-0.16, 0.18, -0.08], [-0.27, 0.16, -0.06], [-0.33, 0.04, -0.03]],
      [[-0.24, -0.3, -0.08], [-0.33, -0.5, -0.06], [-0.35, -0.7, -0.02]],
    ];
    for (const w of wisps) strands.push({ pts: w.map(([x, y, z]) => V(x, y, z)), w: 0.004, h: 0.002, wisp: true });
  }

  if (style === "ponytail") {
    const tie = new THREE.Vector3(0, 0.05 * s[1], -0.21 * s[2]);
    const off = (x: number, y: number, z: number) => tie.clone().add(new THREE.Vector3(x, y, z));
    for (let k = 0; k < 6; k++) {
      const dx = (k - 2.5) * 0.012;
      strands.push({ pts: [off(dx, 0.01, 0.02), off(dx * 1.5, -0.05, -0.07), off(dx * 2.2, -0.2, -0.1), off(dx * 1.4, -0.42, -0.07)], w: 0.028, h: 0.018 });
    }
  }
  if (style === "bun") {
    for (let k = 0; k < 5; k++) {
      const a = Math.PI - 0.7 + k * 0.35;
      strands.push({ pts: [P(a, 1.1, 0.226), P(a, 1.5, 0.232), P(a, 1.8, 0.226)], w: 0.035, h: 0.012 });
    }
  }
  return strands;
}

/** Fills the space under long hair so no gaps show between strands. */
function useCurtain(length: number, flare: number) {
  return useMemo(() => {
    const pts: THREE.Vector2[] = [];
    for (let i = 20; i >= 0; i--) {
      const t = i / 20;
      pts.push(new THREE.Vector2(0.21 + Math.sin(Math.min(t * 1.5, 1) * Math.PI * 0.5) * flare, -0.02 - t * length));
    }
    // Lathe phi = 0 is the front; leave the front open.
    const g = new THREE.LatheGeometry(pts, 40, 1.45, Math.PI * 2 - 2.9);
    g.scale(1.04, 1, 0.86);
    g.translate(0, 0, -0.025);
    g.computeVertexNormals();
    return g;
  }, [length, flare]);
}

function Hair({ appearance, scale }: { appearance: Appearance; scale: V3 }) {
  const style = appearance.hairstyle;
  const bangs = appearance.bangs ?? "side_part";
  const color = appearance.hair_color;
  const ramp = useToonRamp([150, 210, 255]);
  const built = useMemo(() => buildHair(style, bangs, scale), [style, bangs, scale]);
  const geos = useMemo(() => built.map((st) => strandGeometry(st.pts, st.w, st.h)), [built]);
  const mat = useMemo(() => new THREE.MeshToonMaterial({ color, gradientMap: ramp, side: THREE.DoubleSide }), [color, ramp]);
  const wispMat = useMemo(() => new THREE.MeshBasicMaterial({ color: shade(color, -0.1) }), [color]);
  const line = shade(color, -0.3);
  const curtain = useCurtain(style === "curly" ? 0.5 : 0.72, style === "curly" ? 0.08 : 0.05);

  return (
    <group>
      {/* Base cap over the skull (hidden under the fringe) and a shell for the back. */}
      <mesh scale={scale} material={mat}>
        <sphereGeometry args={[R * 1.05, 48, 24, 0, Math.PI * 2, 0, Math.PI * 0.34]} />
      </mesh>
      <mesh scale={scale} material={mat}>
        <sphereGeometry args={[R * 1.045, 48, 24, Math.PI / 2 + 1.35, Math.PI * 2 - 2.7, 0, Math.PI * 0.7]} />
      </mesh>
      {LONG.includes(style) && <mesh geometry={curtain} material={mat} />}
      {geos.map((g, i) =>
        built[i].wisp ? (
          <mesh key={i} geometry={g} material={wispMat} />
        ) : (
          <mesh key={i} geometry={g} material={mat}>
            <Outlines thickness={LINE} color={line} />
          </mesh>
        ),
      )}
      {style === "bun" && (
        <group position={[0, 0.17 * scale[1], -0.12]}>
          <mesh material={mat}>
            <sphereGeometry args={[0.085, 24, 18]} />
            <Outlines thickness={LINE} color={line} />
          </mesh>
          <mesh rotation={[0.6, 0, 0]} material={mat}>
            <torusGeometry args={[0.07, 0.022, 10, 28]} />
          </mesh>
        </group>
      )}
      {style === "ponytail" && (
        <mesh position={[0, 0.05 * scale[1], -0.205 * scale[2]]}>
          <torusGeometry args={[0.024, 0.009, 8, 20]} />
          <meshBasicMaterial color={shade(appearance.outfit_color, -0.1)} />
        </mesh>
      )}
    </group>
  );
}

// ------------------------------------------------------------- accessories

const GOLD = <meshStandardMaterial color="#e3c27a" metalness={0.85} roughness={0.22} />;

function HeadAccessories({ appearance, scale }: { appearance: Appearance; scale: V3 }) {
  switch (appearance.style) {
    case "elegant":
      return (
        <>
          {([-1, 1] as const).map((s) => (
            <group key={s} position={[s * 0.178 * scale[0], -0.07, -0.005]} rotation={[0, s * 0.35, 0]}>
              <mesh position={[0, -0.03, 0]}>
                <torusGeometry args={[0.028, 0.0028, 8, 40]} />
                {GOLD}
              </mesh>
            </group>
          ))}
        </>
      );
    case "sporty":
      return (
        <mesh position={[0, 0.105, -0.01]} rotation={[-0.42, 0, 0]} scale={[1.1, 1, 1.15]}>
          <torusGeometry args={[R, 0.013, 10, 48]} />
          <meshBasicMaterial color={appearance.outfit_color} />
          <Outlines thickness={LINE} color={shade(appearance.outfit_color, -0.4)} />
        </mesh>
      );
    case "artsy":
      return (
        <group position={[0, -0.022, 0.218]}>
          {([-1, 1] as const).map((s) => (
            <mesh key={s} position={[s * 0.064, 0, -0.006]}>
              <torusGeometry args={[0.042, 0.003, 8, 36]} />
              <meshBasicMaterial color="#3a2a2e" />
            </mesh>
          ))}
          <mesh rotation={[0, 0, Math.PI / 2]}>
            <cylinderGeometry args={[0.0025, 0.0025, 0.04, 8]} />
            <meshBasicMaterial color="#3a2a2e" />
          </mesh>
        </group>
      );
    default:
      return null;
  }
}

// ------------------------------------------------------------- body

/** Slender torso silhouette: [radius, height], bottom to top. */
const SKIN_TORSO: [number, number][] = [
  [0, 0.5], [0.168, 0.5], [0.172, 0.62], [0.148, 0.76], [0.126, 0.87], [0.148, 0.97], [0.176, 1.06],
  [0.178, 1.13], [0.158, 1.2], [0.118, 1.25], [0.06, 1.3], [0.04, 1.34], [0, 1.34],
];

/** A garment: the torso grown by `offset`, cut at a neckline. */
function garment(offset: number, top: number, neck: number): [number, number][] {
  const pts = SKIN_TORSO.filter(([r, y]) => y < top && r > 0).map(([r, y]) => [r + offset, y] as [number, number]);
  return [[0, 0.5], ...pts, [neck, top], [0, top]];
}

const CLOTHING: Record<Outfit, [number, number][]> = {
  open_shirt: garment(0.008, 1.27, 0.07), // white tee under the open shirt
  tee: garment(0.01, 1.275, 0.075),
  sweater: garment(0.016, 1.29, 0.066),
  hoodie: garment(0.026, 1.29, 0.08),
  blazer: garment(0.016, 1.28, 0.078),
  tank: garment(0.008, 1.12, 0.175),
  dress: [[0, 0.42], [0.29, 0.42], [0.23, 0.6], [0.165, 0.74], [0.134, 0.87], [0.156, 0.97], [0.184, 1.06], [0.186, 1.125], [0, 1.125]],
};

/** Upper-arm sleeve length; long sleeves continue over the forearm. */
const SLEEVE: Record<Outfit, number> = { open_shirt: 0.24, tee: 0.1, sweater: 0.25, hoodie: 0.25, blazer: 0.25, tank: 0, dress: 0 };
const LONG_SLEEVE: Outfit[] = ["sweater", "hoodie", "blazer"];

function useLathe(profile: [number, number][], opts: { sx?: number; sz?: number; open?: number } = {}) {
  const { sx = 1.06, sz = 0.66, open = 0 } = opts;
  return useMemo(() => {
    // LatheGeometry needs the profile bottom-to-top for outward normals.
    const pts = [...profile].sort((a, b) => a[1] - b[1]).map(([r, y]) => new THREE.Vector2(r, y));
    const g = open ? new THREE.LatheGeometry(pts, 56, open, Math.PI * 2 - open * 2) : new THREE.LatheGeometry(pts, 56);
    g.scale(sx, 1, sz);
    g.computeVertexNormals();
    return g;
  }, [profile, sx, sz, open]);
}

// ------------------------------------------------------------- arms & hands

type FingerPose = "relax" | "open" | "peace";
/** Sideways spread per finger (V sign). */
const SPREAD: Record<FingerPose, number[]> = { relax: [0, 0, 0, 0, 0], open: [0, -0.12, 0, 0.1, 0.2], peace: [0, -0.22, 0.22, 0, 0] };
/** Curl per finger: thumb, index, middle, ring, pinky. */
const CURL: Record<FingerPose, number[]> = {
  relax: [0.35, 0.45, 0.55, 0.65, 0.75],
  open: [0.1, 0.02, 0, 0.04, 0.1],
  peace: [1.3, 0, 0, 2.1, 2.1],
};

/** Joint angles for one arm. sz raises the arm out to the side, sx forwards. */
export type ArmPose = { sx: number; sz: number; ex: number; ez: number; wx: number; wy: number; wz: number; fingers: FingerPose; wave?: boolean };

const rest = (s: 1 | -1): ArmPose => ({ sx: 0.05, sz: s * 0.1, ex: -0.12, ez: 0, wx: 0, wy: 0, wz: 0, fingers: "relax" });

/** Gesture poses, tuned for the 3/4 body turn. */
const POSES = {
  wave: (s: 1 | -1): ArmPose => ({ sx: -0.25, sz: s * 2.35, ex: 0, ez: s * 0.8, wx: 0, wy: s * 1.5, wz: 0, fingers: "open", wave: true }),
  cheek: (s: 1 | -1): ArmPose => ({ sx: -1.75, sz: -s * 0.12, ex: -1.95, ez: 0, wx: 0.35, wy: s * 0.6, wz: 0, fingers: "relax" }),
  peace: (s: 1 | -1): ArmPose => ({ sx: -1.85, sz: s * 0.28, ex: -2.1, ez: 0, wx: 0.15, wy: s * 1.57, wz: 0, fingers: "peace" }),
};

const FINGER_LEN = [0.022, 0.026, 0.029, 0.026, 0.021];

function Hand({ side, skin, line, finger }: { side: 1 | -1; skin: THREE.Material; line: string; finger: (i: number) => (g: THREE.Group | null) => void }) {
  return (
    <group>
      {/* Palm: thin across the hand, facing the body when the arm hangs. */}
      <mesh position={[0, -0.034, 0]} scale={[0.42, 1, 0.9]} material={skin}>
        <sphereGeometry args={[0.032, 16, 12]} />
        <Outlines thickness={LINE * 0.8} color={line} />
      </mesh>
      {[0.017, 0.0058, -0.0058, -0.017].map((z, i) => (
        <group key={i} position={[0, -0.062, z]} ref={finger(i + 1)}>
          <mesh position={[0, -FINGER_LEN[i + 1] / 2, 0]} material={skin}>
            <capsuleGeometry args={[0.0068, FINGER_LEN[i + 1], 6, 10]} />
            <Outlines thickness={LINE * 0.7} color={line} />
          </mesh>
        </group>
      ))}
      <group position={[-side * 0.004, -0.028, 0.026]} rotation={[0.5, 0, 0]} ref={finger(0)}>
        <mesh position={[0, -FINGER_LEN[0] / 2, 0]} material={skin}>
          <capsuleGeometry args={[0.0075, FINGER_LEN[0], 6, 10]} />
          <Outlines thickness={LINE * 0.7} color={line} />
        </mesh>
      </group>
    </group>
  );
}

function Arm({ side, skin, sleeve, upperSleeve, forearmSleeve, cuff, skinLine, clothLine, pose }: {
  side: 1 | -1;
  skin: THREE.Material;
  sleeve: THREE.Material;
  upperSleeve: number;
  forearmSleeve: boolean;
  cuff?: string;
  skinLine: string;
  clothLine: string;
  pose: React.RefObject<ArmPose>;
}) {
  const shoulder = useRef<THREE.Group>(null);
  const elbow = useRef<THREE.Group>(null);
  const wrist = useRef<THREE.Group>(null);
  const fingers = useRef<(THREE.Group | null)[]>([]);
  const finger = useCallback(
    (i: number) => (g: THREE.Group | null) => {
      fingers.current[i] = g;
    },
    [],
  );
  useFrame(({ clock }, delta) => {
    const p = pose.current;
    const d = (cur: number, to: number, k = 5) => THREE.MathUtils.damp(cur, to, k, delta);
    if (shoulder.current) {
      shoulder.current.rotation.x = d(shoulder.current.rotation.x, p.sx);
      shoulder.current.rotation.z = d(shoulder.current.rotation.z, p.sz);
    }
    if (elbow.current) {
      elbow.current.rotation.x = d(elbow.current.rotation.x, p.ex);
      const wave = p.wave ? Math.sin(clock.elapsedTime * 9) * 0.4 : 0;
      elbow.current.rotation.z = d(elbow.current.rotation.z, p.ez + wave, p.wave ? 14 : 5);
    }
    if (wrist.current) {
      wrist.current.rotation.x = d(wrist.current.rotation.x, p.wx);
      wrist.current.rotation.y = d(wrist.current.rotation.y, p.wy);
      wrist.current.rotation.z = d(wrist.current.rotation.z, p.wz);
    }
    const curl = CURL[p.fingers];
    fingers.current.forEach((f, i) => {
      if (!f) return;
      f.rotation.z = d(f.rotation.z, -side * curl[i] * (i === 0 ? 0.6 : 1), 8);
      if (i > 0) f.rotation.x = d(f.rotation.x, SPREAD[p.fingers][i], 8);
    });
  });
  const sleeved = upperSleeve > 0;
  return (
    <group ref={shoulder} position={[side * 0.19, 1.19, 0]} rotation={[0.05, 0, side * 0.1]}>
      <mesh material={sleeved ? sleeve : skin}>
        <sphereGeometry args={[sleeved ? 0.045 : 0.036, 24, 16]} />
      </mesh>
      <mesh position={[0, -0.125, 0]} material={skin}>
        <capsuleGeometry args={[0.032, 0.2, 8, 16]} />
        <Outlines thickness={LINE} color={skinLine} />
      </mesh>
      {sleeved && (
        <mesh position={[0, -upperSleeve / 2, 0]} material={sleeve}>
          <capsuleGeometry args={[0.043, upperSleeve, 8, 16]} />
          <Outlines thickness={LINE} color={clothLine} />
        </mesh>
      )}
      <group ref={elbow} position={[0, -0.25, 0]}>
        <mesh position={[0, -0.1, 0]} material={skin}>
          <capsuleGeometry args={[0.028, 0.18, 8, 16]} />
          <Outlines thickness={LINE} color={skinLine} />
        </mesh>
        {forearmSleeve && (
          <mesh position={[0, -0.075, 0]} material={sleeve}>
            <capsuleGeometry args={[0.039, 0.14, 8, 16]} />
            <Outlines thickness={LINE} color={clothLine} />
          </mesh>
        )}
        {cuff && (
          <mesh position={[0, 0.005, 0]}>
            <cylinderGeometry args={[0.047, 0.045, 0.055, 20]} />
            <meshBasicMaterial color={cuff} />
            <Outlines thickness={LINE} color={clothLine} />
          </mesh>
        )}
        <group ref={wrist} position={[0, -0.215, 0]}>
          <Hand side={side} skin={skin} line={skinLine} finger={finger} />
        </group>
      </group>
    </group>
  );
}

function OutfitMesh({ appearance, cloth, ramp }: { appearance: Appearance; cloth: THREE.Material; ramp: THREE.Texture }) {
  const outfit = appearance.outfit;
  const inner = useLathe(CLOTHING[outfit]);
  const shirt = useLathe(garment(0.026, 1.285, 0.086), { open: 0.34 });
  const clothLine = shade(appearance.outfit_color, -0.42);
  const accent = shade(appearance.outfit_color, -0.12);
  const isShirt = outfit === "open_shirt";
  const tee = useMemo(() => new THREE.MeshToonMaterial({ color: "#f5f2ee", gradientMap: ramp }), [ramp]);
  const strapped = outfit === "tank" || outfit === "dress";
  return (
    <group>
      <mesh geometry={inner} material={isShirt ? tee : cloth}>
        <Outlines thickness={LINE} color={isShirt ? "#8c8580" : clothLine} />
      </mesh>
      {isShirt && (
        <group>
          <mesh geometry={shirt} material={cloth}>
            <Outlines thickness={LINE} color={clothLine} />
          </mesh>
          {/* Spread collar */}
          {([-1, 1] as const).map((s) => (
            <mesh key={s} position={[s * 0.07, 1.262, 0.06]} rotation={[-0.55, s * 0.55, s * 0.95]} material={cloth}>
              <boxGeometry args={[0.07, 0.048, 0.006]} />
              <Outlines thickness={LINE} color={clothLine} />
            </mesh>
          ))}
          {/* Chest pocket */}
          <mesh position={[0.085, 1.09, 0.13]} rotation={[0, 0.55, 0]} material={cloth}>
            <boxGeometry args={[0.052, 0.058, 0.006]} />
            <Outlines thickness={LINE} color={clothLine} />
          </mesh>
        </group>
      )}
      {strapped &&
        ([-1, 1] as const).map((s) => (
          <mesh key={s} position={[s * 0.1, 1.185, 0]} rotation={[0, 0, s * -0.18]} material={cloth}>
            <boxGeometry args={[0.02, 0.13, 0.14]} />
          </mesh>
        ))}
      {outfit === "sweater" && (
        <mesh position={[0, 1.286, 0]} rotation={[Math.PI / 2, 0, 0]} scale={[1.08, 0.7, 1]}>
          <torusGeometry args={[0.07, 0.014, 12, 40]} />
          <meshBasicMaterial color={accent} />
        </mesh>
      )}
      {outfit === "hoodie" && (
        <group>
          <mesh position={[0, 1.29, -0.055]} rotation={[Math.PI / 2 + 0.3, 0, 0]} scale={[1.12, 0.9, 1]}>
            <torusGeometry args={[0.105, 0.038, 14, 40]} />
            <meshToonMaterial color={accent} gradientMap={ramp} />
            <Outlines thickness={LINE} color={clothLine} />
          </mesh>
          {([-1, 1] as const).map((s) => (
            <mesh key={s} position={[s * 0.028, 1.17, 0.14]} rotation={[0.1, 0, 0]}>
              <cylinderGeometry args={[0.003, 0.003, 0.14, 6]} />
              <meshBasicMaterial color="#f4efe9" />
            </mesh>
          ))}
        </group>
      )}
      {outfit === "blazer" && (
        <group>
          <mesh position={[0, 1.18, 0.135]} rotation={[-0.2, 0, Math.PI]}>
            <circleGeometry args={[0.07, 3]} />
            <meshToonMaterial color="#f6f2ec" gradientMap={ramp} />
          </mesh>
          {([-1, 1] as const).map((s) => (
            <mesh key={s} position={[s * 0.04, 1.17, 0.14]} rotation={[-0.2, s * 0.25, s * 0.4]}>
              <boxGeometry args={[0.02, 0.12, 0.006]} />
              <meshBasicMaterial color={shade(appearance.outfit_color, 0.08)} />
            </mesh>
          ))}
        </group>
      )}
    </group>
  );
}

// ------------------------------------------------------------- avatar

export type Gesture = "none" | "wave" | "cheek" | "peace" | "wink" | "smile";
export type Reaction = "idle" | "thinking" | "happy";
/** Her simulated state: changes how lively she looks. */
export type Mood = "awake" | "away" | "resting" | "sleeping";

const GESTURE_TIME: Record<Exclude<Gesture, "none">, number> = { wave: 2.8, cheek: 3.6, peace: 2.6, wink: 1.3, smile: 2.4 };
const IDLE: Gesture[] = ["cheek", "smile", "peace", "wink", "cheek", "smile"];

type ModelProps = Props & {
  /** Hold a gesture (used by previews); otherwise gestures are scheduled. */
  gesture?: Gesture;
  reaction?: Reaction;
  /** Wave hello on first appearance. */
  greet?: boolean;
  mood?: Mood;
};

export function AvatarModel({ appearance, animate = true, followPointer = true, gesture: forced, reaction = "idle", greet = false, mood = "awake" }: ModelProps) {
  const head = useRef<THREE.Group>(null);
  const body = useRef<THREE.Group>(null);
  const nextBlink = useRef(2);
  const ramp = useToonRamp();
  const faceRamp = useToonRamp([232, 248, 255]);
  const scale = FACE[appearance.face].scale;
  const expr = useRef<Expression>({ eyeL: "open", eyeR: "open", mouth: "soft", blush: 0.8 });
  const leftArm = useRef<ArmPose>(rest(-1));
  const rightArm = useRef<ArmPose>(rest(1));
  const active = useRef<{ g: Gesture; until: number } | null>(null);
  const nextIdle = useRef(11);
  const greeted = useRef(!greet);
  const now = useRef(0);

  const skinMat = useMemo(() => new THREE.MeshToonMaterial({ color: appearance.skin_tone, gradientMap: ramp }), [appearance.skin_tone, ramp]);
  // Faces stay mostly flat-lit, as in illustration.
  const faceMat = useMemo(() => new THREE.MeshToonMaterial({ color: appearance.skin_tone, gradientMap: faceRamp }), [appearance.skin_tone, faceRamp]);
  const clothMat = useMemo(
    () => new THREE.MeshToonMaterial({ color: appearance.outfit_color, gradientMap: ramp, side: THREE.DoubleSide }),
    [appearance.outfit_color, ramp],
  );
  const headGeo = useHeadGeometry(appearance.face);
  const torso = useLathe(SKIN_TORSO);
  const skinLine = shade(appearance.skin_tone, -0.38);
  const clothLine = shade(appearance.outfit_color, -0.42);
  const brow = mix(shade(appearance.hair_color, 0.1), "#3b2620", 0.35);
  const outfit = appearance.outfit;

  const play = (g: Gesture) => {
    if (g !== "none") active.current = { g, until: now.current + GESTURE_TIME[g] };
  };

  useFrame(({ clock, pointer }, delta) => {
    const t = clock.elapsedTime;
    now.current = t;
    // ---- pick what she is doing
    const asleep = mood === "sleeping";
    if (animate && !forced) {
      // Asleep or on a break: no hello, no idle gestures.
      if (asleep || mood === "away") greeted.current = true;
      if (!greeted.current && t > 0.8) {
        greeted.current = true;
        play("wave");
      }
      if (active.current && t > active.current.until) active.current = null;
      if (!active.current && reaction === "idle" && t > nextIdle.current) {
        if (mood === "awake") play(IDLE[Math.floor(Math.random() * IDLE.length)]);
        else if (mood === "resting") play("smile"); // sleepy and soft: only small smiles
        nextIdle.current = t + (mood === "resting" ? 16 : 9) + Math.random() * 6;
      }
    }
    const g: Gesture = forced ?? active.current?.g ?? "none";

    // ---- pose and expression
    const e: Expression = { eyeL: "open", eyeR: "open", mouth: "soft", blush: 0.8 };
    let left = rest(-1);
    let right = rest(1);
    let tilt = 0;
    let nod = 0;
    if (reaction === "thinking") {
      left = POSES.cheek(-1);
      tilt = 0.12;
      nod = -0.1; // looks up, thinking
    } else if (reaction === "happy") {
      e.eyeL = e.eyeR = "happy";
      e.mouth = "happy";
      e.blush = 1;
      tilt = 0.08;
    }
    switch (g) {
      case "wave":
        right = POSES.wave(1);
        e.mouth = "smile";
        tilt = 0.08;
        break;
      case "cheek":
        left = POSES.cheek(-1);
        e.mouth = "smile";
        e.blush = 0.95;
        tilt = -0.1;
        break;
      case "peace":
        left = POSES.peace(-1);
        e.eyeL = "happy";
        e.mouth = "happy";
        e.blush = 1;
        tilt = 0.1;
        break;
      case "wink":
        e.eyeL = "happy";
        e.mouth = "smile";
        e.blush = 1;
        tilt = 0.06;
        break;
      case "smile":
        e.eyeL = e.eyeR = "happy";
        e.mouth = "smile";
        e.blush = 0.95;
        tilt = 0.05;
        break;
    }
    let lookAside = 0;
    if (asleep && !forced) {
      e.eyeL = e.eyeR = "closed";
      e.mouth = "soft";
      e.blush = 0.6;
      left = rest(-1);
      right = rest(1);
      tilt = 0.16;
      nod = 0.14; // head lowered
    } else if (mood === "away" && !forced) {
      lookAside = 0.32;
    }
    // Blink unless the eyes are already shut; slow, heavy blinks when sleepy.
    if (animate && !asleep) {
      const long = mood === "resting" ? 0.38 : 0.13;
      const phase = t - nextBlink.current;
      const blinking = phase > 0 && phase < long;
      if (phase >= long) nextBlink.current = t + (mood === "resting" ? 1.8 : 2.5) + Math.random() * 3;
      if (blinking) {
        if (e.eyeL === "open") e.eyeL = "closed";
        if (e.eyeR === "open") e.eyeR = "closed";
      }
    }
    expr.current = e;
    leftArm.current = left;
    rightArm.current = right;

    if (!animate) return;
    // Slower, deeper breathing while asleep.
    if (body.current) body.current.scale.y = 1 + (asleep ? Math.sin(t * 0.8) * 0.008 : Math.sin(t * 1.5) * 0.005);
    if (head.current) {
      const follow = followPointer && mood === "awake";
      const px = follow ? pointer.x : 0;
      const py = follow ? pointer.y : 0;
      const ty = -0.08 + lookAside + px * 0.24 + Math.sin(t * 0.45) * 0.04;
      const tx = 0.03 + nod - py * 0.1 + Math.sin(t * 0.6) * 0.015;
      const tz = 0.05 + tilt + Math.sin(t * 0.35) * 0.02;
      head.current.rotation.y = THREE.MathUtils.damp(head.current.rotation.y, ty, 3, delta);
      head.current.rotation.x = THREE.MathUtils.damp(head.current.rotation.x, tx, 3, delta);
      head.current.rotation.z = THREE.MathUtils.damp(head.current.rotation.z, tz, 4, delta);
    }
  });

  return (
    <group
      onClick={(ev) => {
        ev.stopPropagation();
        if (mood !== "sleeping") play("wink");
      }}
    >
      <group ref={body} rotation={[0, BODY_TURN, 0]}>
        <mesh geometry={torso} material={skinMat}>
          <Outlines thickness={LINE} color={skinLine} />
        </mesh>
        <OutfitMesh appearance={appearance} cloth={clothMat} ramp={ramp} />
        {([-1, 1] as const).map((s) => (
          <Arm
            key={s}
            side={s}
            skin={skinMat}
            sleeve={clothMat}
            upperSleeve={SLEEVE[outfit]}
            forearmSleeve={LONG_SLEEVE.includes(outfit)}
            cuff={outfit === "open_shirt" ? mix(appearance.outfit_color, "#e9e4dc", 0.6) : undefined}
            skinLine={skinLine}
            clothLine={clothLine}
            pose={s < 0 ? leftArm : rightArm}
          />
        ))}
        <mesh position={[0, 1.4, -0.01]} material={skinMat}>
          <cylinderGeometry args={[0.037, 0.045, 0.22, 24]} />
          <Outlines thickness={LINE} color={skinLine} />
        </mesh>
        {appearance.style === "elegant" && (
          <group>
            <mesh position={[0, 1.272, 0.01]} rotation={[Math.PI / 2 - 0.3, 0, 0]} scale={[1.05, 0.72, 1]}>
              <torusGeometry args={[0.078, 0.0026, 8, 48]} />
              {GOLD}
            </mesh>
            <mesh position={[0, 1.232, 0.082]}>
              <sphereGeometry args={[0.007, 12, 12]} />
              {GOLD}
            </mesh>
          </group>
        )}
      </group>
      <group ref={head} position={[0, HEAD_Y, 0]} rotation={[0.03, -0.08, 0.05]} scale={0.93}>
        <mesh geometry={headGeo} material={faceMat}>
          <Outlines thickness={LINE} color={skinLine} />
        </mesh>
        {([-1, 1] as const).map((s) => (
          <mesh key={s} position={[s * 0.176 * scale[0], -0.035, -0.012]} scale={[0.4, 0.9, 0.6]} material={skinMat}>
            <sphereGeometry args={[0.034, 16, 12]} />
          </mesh>
        ))}
        <Eyes iris={appearance.eye_color} brow={brow} face={appearance.face} expr={expr} />
        <FaceDetails geo={headGeo} skin={appearance.skin_tone} mole={!!appearance.beauty_mark} expr={expr} />
        <Hair appearance={appearance} scale={scale} />
        <HeadAccessories appearance={appearance} scale={scale} />
      </group>
    </group>
  );
}

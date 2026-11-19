"use client";

// A procedural anime / manhwa-style companion: cel shading with ink outlines,
// hand-painted canvas eyes and lips mapped onto the face, and hair built from
// individual tapered strands. Every appearance option updates it live.
// Replace it with a real asset by setting appearance.model_url.

import { Outlines } from "@react-three/drei";
import { useFrame } from "@react-three/fiber";
import { useCallback, useMemo, useRef } from "react";
import * as THREE from "three";
import type { Appearance, Bangs, Bust, Face, Figure, Hairstyle, Outfit } from "@/types";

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

/**
 * Three-band ramp for cel shading. With `soft` (a share of the ramp), each band
 * edge becomes a short smooth blend instead of a hard step: still cel bands, but
 * no jagged terminator lines on gently curved surfaces such as skin.
 */
function useToonRamp(bands: [number, number, number] = [110, 190, 255], soft = 0) {
  const [a, b, c] = bands;
  return useMemo(() => {
    const n = soft ? 64 : 3;
    const data = new Uint8Array(n);
    for (let i = 0; i < n; i++) {
      const u = (i + 0.5) / n;
      const lo = THREE.MathUtils.smoothstep(u, 1 / 3 - soft, 1 / 3 + soft);
      const hi = THREE.MathUtils.smoothstep(u, 2 / 3 - soft, 2 / 3 + soft);
      data[i] = soft ? Math.round(a + (b - a) * lo + (c - b) * hi) : [a, b, c][i];
    }
    const t = new THREE.DataTexture(data, n, 1, THREE.RedFormat);
    t.minFilter = t.magFilter = soft ? THREE.LinearFilter : THREE.NearestFilter;
    t.generateMipmaps = false;
    t.needsUpdate = true;
    return t;
  }, [a, b, c, soft]);
}

/**
 * Vertex normals that stay smooth across seams: lathes and loops repeat their
 * first column at the end (and many points at a pole), and plain
 * computeVertexNormals gives each copy a one-sided normal. That shows as a
 * crease down the front of every limb and cracks in the outline hull.
 */
function smoothNormals(g: THREE.BufferGeometry) {
  g.computeVertexNormals();
  const p = g.attributes.position;
  const n = g.attributes.normal;
  const groups = new Map<string, number[]>();
  for (let i = 0; i < p.count; i++) {
    const key = `${Math.round(p.getX(i) * 1e4)},${Math.round(p.getY(i) * 1e4)},${Math.round(p.getZ(i) * 1e4)}`;
    const list = groups.get(key);
    if (list) list.push(i);
    else groups.set(key, [i]);
  }
  const v = new THREE.Vector3();
  for (const list of groups.values()) {
    if (list.length < 2) continue;
    v.set(0, 0, 0);
    for (const i of list) v.add(new THREE.Vector3().fromBufferAttribute(n, i));
    v.normalize();
    for (const i of list) n.setXYZ(i, v.x, v.y, v.z);
  }
  return g;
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
/**
 * open, closed, happy: everyday eyes. The emote eyes are open eyes with a
 * lowered lid and their own brow: angry (narrowed, brows pulled down to the
 * nose), sad (drooping lids, inner brows raised), shy (half-lowered lids) and
 * wide (surprised: brows raised high).
 */
type EyeKind = "open" | "closed" | "happy" | "angry" | "sad" | "shy" | "wide";
const EYE_KINDS: EyeKind[] = ["open", "closed", "happy", "angry", "sad", "shy", "wide"];

/** Brow per eye kind: turn (positive raises the inner end, by the nose) and lift. */
const BROW: Partial<Record<EyeKind, { turn: number; lift: number }>> = {
  angry: { turn: -0.32, lift: 8 },
  sad: { turn: 0.3, lift: -4 },
  shy: { turn: 0.14, lift: -2 },
  wide: { turn: 0.04, lift: -16 },
};

function drawBrow(ctx: CanvasRenderingContext2D, brow: string, kind: EyeKind) {
  const b = BROW[kind] ?? { turn: 0, lift: 0 };
  ctx.save();
  // Turned about its middle.
  ctx.translate(136, 52 + b.lift);
  ctx.rotate(b.turn);
  ctx.translate(-136, -52);
  // Brow: slim, tapered, gently angled.
  ctx.fillStyle = brow;
  ctx.beginPath();
  ctx.moveTo(66, 66);
  ctx.quadraticCurveTo(128, 34, 206, 42);
  ctx.quadraticCurveTo(210, 47, 202, 49);
  ctx.quadraticCurveTo(132, 46, 70, 72);
  ctx.closePath();
  ctx.fill();
  ctx.restore();
}

/**
 * Lowers the upper lid for the emote eyes: erases the eye above the new lid
 * line (the skin shows through the decal) and draws the lash along it.
 */
function lowerLid(ctx: CanvasRenderingContext2D, kind: EyeKind, lash: string) {
  // The new lid line, from the inner corner to the outer one.
  const line: Partial<Record<EyeKind, (p: CanvasRenderingContext2D) => void>> = {
    // Narrowed, lowest by the nose.
    angry: (p) => {
      p.moveTo(56, 146);
      p.quadraticCurveTo(140, 124, 218, 104);
    },
    // Drooping towards the outer corner.
    sad: (p) => {
      p.moveTo(58, 132);
      p.quadraticCurveTo(140, 104, 218, 130);
    },
    // Half-lowered, looking down.
    shy: (p) => {
      p.moveTo(58, 152);
      p.bezierCurveTo(84, 128, 162, 118, 216, 136);
    },
  };
  const draw = line[kind];
  if (!draw) return;
  ctx.save();
  ctx.globalCompositeOperation = "destination-out";
  ctx.beginPath();
  draw(ctx);
  ctx.lineTo(256, 0);
  ctx.lineTo(0, 0);
  ctx.closePath();
  ctx.fill();
  ctx.restore();
  ctx.strokeStyle = lash;
  ctx.lineWidth = 9;
  ctx.lineCap = "round";
  ctx.beginPath();
  draw(ctx);
  ctx.stroke();
}

function drawEye(ctx: CanvasRenderingContext2D, iris: string, brow: string, flip: boolean, kind: EyeKind) {
  const S = 256;
  ctx.clearRect(0, 0, S, S);
  ctx.save();
  if (flip) {
    ctx.translate(S, 0);
    ctx.scale(-1, 1);
  }

  const lash = "#1f1416";
  if (kind === "closed" || kind === "happy") {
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
    drawBrow(ctx, brow, kind);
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
  lowerLid(ctx, kind, lash);
  drawBrow(ctx, brow, kind);
  ctx.restore();
}

/** soft: resting lips. The emote mouths: pout (angry), frown (sad), o (surprised), wavy (shy). */
type MouthKind = "soft" | "smile" | "happy" | "pout" | "frown" | "o" | "wavy";

export type Expression = {
  eyeL: EyeKind;
  eyeR: EyeKind;
  mouth: MouthKind;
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
    const make = (flip: boolean) => {
      const out = {} as Record<EyeKind, THREE.Texture>;
      for (const k of EYE_KINDS) out[k] = canvasTexture(256, 256, (c) => drawEye(c, iris, brow, flip, k));
      return out;
    };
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
      pout: canvasTexture(128, 64, (c) => {
        // Angry pout: small pressed lips, corners turned down.
        c.fillStyle = lip;
        c.beginPath();
        c.moveTo(44, 34);
        c.quadraticCurveTo(64, 24, 84, 34);
        c.quadraticCurveTo(64, 46, 44, 34);
        c.fill();
        c.strokeStyle = shade(lip, -0.36);
        c.lineWidth = 2.8;
        c.beginPath();
        c.moveTo(40, 36);
        c.quadraticCurveTo(64, 24, 88, 36);
        c.stroke();
      }),
      frown: canvasTexture(128, 64, (c) => {
        // Sad: a soft downturned line over a thin lower lip.
        c.fillStyle = shade(lip, 0.04);
        c.beginPath();
        c.moveTo(40, 36);
        c.quadraticCurveTo(64, 28, 88, 36);
        c.quadraticCurveTo(64, 44, 40, 36);
        c.fill();
        c.strokeStyle = shade(lip, -0.34);
        c.lineWidth = 2.6;
        c.beginPath();
        c.moveTo(34, 38);
        c.quadraticCurveTo(64, 24, 94, 38);
        c.stroke();
      }),
      o: canvasTexture(128, 64, (c) => {
        // Surprised: a small open "o".
        c.fillStyle = "#8f3442";
        c.beginPath();
        c.ellipse(64, 32, 10, 13, 0, 0, Math.PI * 2);
        c.fill();
        c.strokeStyle = shade(lip, -0.36);
        c.lineWidth = 3;
        c.stroke();
      }),
      wavy: canvasTexture(128, 64, (c) => {
        // Shy: a tiny wobbly line.
        c.strokeStyle = shade(lip, -0.34);
        c.lineWidth = 2.6;
        c.lineCap = "round";
        c.beginPath();
        c.moveTo(42, 32);
        c.bezierCurveTo(48, 26, 54, 26, 58, 32);
        c.bezierCurveTo(62, 38, 68, 38, 72, 32);
        c.bezierCurveTo(76, 26, 82, 26, 86, 32);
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
    const taper = t < 0.12 ? 0.75 + 0.25 * (t / 0.12) : 1 - 0.96 * Math.pow(THREE.MathUtils.smoothstep(t, 0.5, 1), 0.85);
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
    const flare = style === "curly" ? 0.085 : style === "long_wavy" ? 0.058 : 0.04;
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
          // Below the shoulders long hair lies on the back instead of hanging behind it.
          const lie = 0.88 - 0.24 * THREE.MathUtils.smoothstep(L * t, 0.3, 0.55);
          // Strands at the sides fall behind the shoulders, clear of the arms.
          const behind = 0.075 * Math.sin(a) ** 2 * THREE.MathUtils.smoothstep(L * t, 0.16, 0.38);
          pts.push(new THREE.Vector3(rho * Math.sin(a) * 1.06, -0.03 - L * t, rho * Math.cos(a) * lie - 0.02 - behind));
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
    // Lies on the back below the shoulders, like the strands over it.
    const p = g.attributes.position;
    for (let i = 0; i < p.count; i++) {
      const x = p.getX(i);
      const z = p.getZ(i);
      const down = -p.getY(i);
      const side = (x * x) / (x * x + z * z + 1e-9);
      p.setZ(i, z * (1 - 0.27 * THREE.MathUtils.smoothstep(down, 0.3, 0.55)) - 0.075 * side * THREE.MathUtils.smoothstep(down, 0.16, 0.38));
    }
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
  // Shorter than the strands, so its edge stays hidden behind their full-width part.
  const curtain = useCurtain(style === "curly" ? 0.44 : 0.62, style === "curly" ? 0.07 : 0.04);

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

type Profile = [number, number][];

/**
 * Resamples a profile through a smooth curve, so lathes have no facets or
 * kinks between the hand-placed points. End caps (radius 0) are kept.
 */
function smooth(p: Profile, step = 0.01): Profile {
  const sorted = [...p].sort((a, b) => a[1] - b[1]);
  const body = sorted.filter(([r]) => r > 0);
  if (body.length < 3) return sorted;
  const curve = new THREE.CatmullRomCurve3(body.map(([r, y]) => new THREE.Vector3(r, y, 0)), false, "centripetal");
  const n = Math.max(body.length * 2, Math.ceil((body[body.length - 1][1] - body[0][1]) / step));
  const out: Profile = curve.getSpacedPoints(n).map((v) => [v.x, v.y]);
  const lo = sorted[0];
  const hi = sorted[sorted.length - 1];
  return [...(lo[0] === 0 ? [lo] : []), ...out, ...(hi[0] === 0 ? [hi] : [])];
}

/**
 * Torso depth as a share of its width, by height, for the front and the back
 * separately: chest forward, lower back arched in, hips rounded behind. This
 * gives the side view its curves; garments use it too, so they follow them.
 */
const FRONT_DEPTH: [number, number][] = [[0.38, 0.62], [0.46, 0.7], [0.55, 0.74], [0.7, 0.7], [0.85, 0.64], [0.95, 0.66], [1.05, 0.72], [1.15, 0.7], [1.25, 0.66], [1.4, 0.7]];
const BACK_DEPTH: [number, number][] = [[0.35, 0.72], [0.5, 0.88], [0.6, 0.83], [0.72, 0.64], [0.85, 0.57], [1.0, 0.6], [1.12, 0.66], [1.25, 0.62], [1.4, 0.7]];

/** Catmull-Rom through the table, so the curvature changes gradually (no flat spots at the points). */
function depthAt(y: number, front: boolean): number {
  const t = front ? FRONT_DEPTH : BACK_DEPTH;
  if (y <= t[0][0]) return t[0][1];
  if (y >= t[t.length - 1][0]) return t[t.length - 1][1];
  let i = 1;
  while (y > t[i][0]) i++;
  const d = (k: number) => t[Math.max(0, Math.min(t.length - 1, k))][1];
  const u = (y - t[i - 1][0]) / (t[i][0] - t[i - 1][0]);
  const [p0, p1, p2, p3] = [d(i - 2), d(i - 1), d(i), d(i + 1)];
  return 0.5 * (2 * p1 + (p2 - p0) * u + (2 * p0 - 5 * p1 + 4 * p2 - p3) * u * u + (3 * p1 - p0 - 3 * p2 + p3) * u * u * u);
}

/** Torso width relative to its radius: shoulders and hips about 1.3 head-widths across. */
const TORSO_SX = 1.2;

/**
 * Proportions: everything below the bust (waist, hips, legs, feet) is drawn
 * in a taller design space and compressed by SQUASH_K on output, so the body
 * is not long-waisted and the legs are not stilts. The bust and everything
 * above it are unchanged. Arms are not squashed (they hang from the shoulder).
 */
const SQUASH_Y0 = 0.98;
const SQUASH_K = 0.92;
const squashY = (y: number) => (y < SQUASH_Y0 ? SQUASH_Y0 - (SQUASH_Y0 - y) * SQUASH_K : y);

/** Applies squashY to a body-space geometry, in place. */
function squashPositions(g: THREE.BufferGeometry) {
  const p = g.attributes.position;
  for (let i = 0; i < p.count; i++) p.setY(i, squashY(p.getY(i)));
  p.needsUpdate = true;
  return g;
}

/**
 * Natural torso silhouette: [radius, height], bottom to top. Waist at 0.85,
 * shoulders at 1.19. From the waist the hips widen gradually and are widest
 * low, at the hip joints, so the lower abdomen has no barrel.
 */
const SKIN_TORSO: Profile = [
  [0, 0.5], [0.176, 0.5], [0.175, 0.54], [0.169, 0.6], [0.159, 0.67], [0.144, 0.75], [0.132, 0.81], [0.127, 0.85], [0.134, 0.92], [0.153, 0.99],
  [0.168, 1.06], [0.176, 1.13], [0.18, 1.19], [0.165, 1.24], [0.11, 1.29], [0.06, 1.325], [0.045, 1.345], [0, 1.35],
];
/**
 * Below the hip line, for the full-body view. The hips stay full down to the
 * top of the thighs (0.41), where the outline meets the thigh outline, then
 * turn in under the buttocks to the crotch.
 */
const PELVIS: Profile = [[0, 0.379], [0.09, 0.382], [0.145, 0.392], [0.158, 0.405], [0.168, 0.43], [0.176, 0.47]];

/** Hip and thigh width per figure; the waist and chest stay the same. */
const HIPS: Record<Figure, number> = { "": 1, slim: 0.94, curvy: 1.1 };

/** The torso for a figure; full adds the pelvis. Hips widen below the waist. */
function torsoProfile(figure: Figure, full: boolean): Profile {
  const hip = HIPS[figure];
  const base = full ? [...PELVIS, ...SKIN_TORSO.slice(1)] : SKIN_TORSO;
  return smooth(base.map(([r, y]) => [r * (1 + (hip - 1) * (1 - THREE.MathUtils.smoothstep(y, 0.64, 0.84))), y]));
}

/** Height of the top of the shoulder line at x (where a strap crosses it). */
function shoulderTop(p: Profile, x: number): number {
  const pts = p.filter(([r]) => r > 0).sort((a, b) => b[1] - a[1]);
  return (pts.find(([r]) => r * TORSO_SX >= Math.abs(x)) ?? pts[0])[1];
}

/** A garment: the torso grown by `offset` from `bottom` up, cut at a neckline. */
function garment(p: Profile, offset: number, top: number, neck: number, bottom = 0.5): Profile {
  const pts = p.filter(([r, y]) => y < top && y >= bottom && r > 0).map(([r, y]) => [r + offset, y] as [number, number]);
  return [[0, bottom], ...pts, [neck, top], [0, top]];
}

/** Torso radius at a height, interpolated. Caps (radius 0) are skipped. */
function radiusAt(p: Profile, y: number): number {
  const pts = p.filter(([r]) => r > 0).sort((a, b) => a[1] - b[1]);
  if (y <= pts[0][1]) return pts[0][0];
  for (let i = 1; i < pts.length; i++) {
    const [r0, y0] = pts[i - 1];
    const [r1, y1] = pts[i];
    if (y <= y1) return r0 + ((r1 - r0) * (y - y0)) / (y1 - y0);
  }
  return pts[pts.length - 1][0];
}

/** A band of the torso between two heights (bikini band, waistbands, briefs), open at both ends. */
function band(p: Profile, from: number, to: number, offset: number): Profile {
  const lowest = Math.min(...p.map(([, y]) => y));
  // Starting at the crotch keeps the closed bottom (briefs, the seat of trousers).
  const start: [number, number] = from <= lowest ? [0, lowest] : [radiusAt(p, from) + offset, from];
  const mid = p.filter(([r, y]) => r > 0 && y > from && y < to).map(([r, y]) => [r + offset, y] as [number, number]);
  return [start, ...mid, [radiusAt(p, to) + offset, to]];
}

/**
 * A bikini in her own skin tone (her mood look) is drawn as bare skin: no
 * cloth pieces, so no outlines or seams across the body.
 */
function isBare(a: Appearance) {
  return a.outfit === "bikini" && a.outfit_color.toLowerCase() === a.skin_tone.toLowerCase();
}

/** Lingerie sets: a bra-like top over a push-up bust, with the briefs. */
const LINGERIE: Outfit[] = ["bikini", "bralette", "babydoll", "bodysuit"];
/** How much each set lifts the bust (bustHeight); 0 for everything else. */
function pushFor(outfit: Outfit) {
  return outfit === "bikini" ? 1 : outfit === "bodysuit" ? 0.4 : LINGERIE.includes(outfit) ? 0.6 : 0;
}

/** Where the babydoll and bralette necklines sit, over the top of the bust. */
const LINGERIE_TOP = 1.105;
/**
 * The bodysuit: a scoop-necked body that runs down into the briefs (its
 * seat). Low down it lies at the briefs' own offset, so the two read as one
 * piece with no hem across the hips.
 */
const BODYSUIT_BOTTOM = 0.5;
function bodysuitProfile(p: Profile): Profile {
  const pts = p
    .filter(([r, y]) => r > 0 && y >= BODYSUIT_BOTTOM && y < 1.11)
    .map(([r, y]) => [r + 0.0062 + 0.0038 * THREE.MathUtils.smoothstep(y, 0.66, 0.8), y] as [number, number]);
  return [[0, BODYSUIT_BOTTOM], ...pts, [0.17, 1.11], [0, 1.11]];
}

/**
 * Babydoll: fitted over the bust, then falling loose and flaring out to a
 * hem over the top of the hips, open at the bottom so the briefs show under it.
 */
function babydollProfile(p: Profile): Profile {
  const hem = 0.52;
  const body = p
    .filter(([r, y]) => r > 0 && y > hem + 0.04 && y < LINGERIE_TOP)
    .map(([r, y]) => [r + 0.008 + 0.06 * THREE.MathUtils.smoothstep(0.99 - y, 0, 0.47), y] as [number, number]);
  return smooth([[radiusAt(p, hem) + 0.072, hem], ...body, [radiusAt(p, LINGERIE_TOP) + 0.008, LINGERIE_TOP], [0, LINGERIE_TOP]]);
}

/**
 * A wrap of cloth from `bottom` up to under the arms (a towel, a bedsheet):
 * snug over the bust, standing off the waist, then falling over the hips and
 * thighs with a slight flare (deepened like the saree skirt, SAREE_SKIRT_WARP).
 * Open at both ends.
 */
const WRAP_TOP = 1.125;
function wrapProfile(p: Profile, bottom: number, flare: number): Profile {
  const hip = radiusAt(p, 0.5) + 0.02;
  const upper = p.filter(([r, y]) => r > 0 && y > 0.56 && y < WRAP_TOP).map(([r, y]) => [Math.max(r + 0.016, hip - 0.4 * (y - 0.5)), y] as [number, number]);
  const pts: [number, number][] = [[hip + flare, bottom]];
  if (bottom < 0) pts.push([hip + flare * 0.6, -0.3], [hip + flare * 0.25, 0.1]);
  return smooth([...pts, [hip + 0.004, 0.36], [hip, 0.5], ...upper, [radiusAt(p, WRAP_TOP) + 0.016, WRAP_TOP]]);
}
const TOWEL_HEM = 0.2;
const SHEET_HEM = -0.62;

/** Top garment per outfit; null when it has none (bikini, and the wraps, built separately). */
function topProfile(outfit: Outfit, p: Profile): Profile | null {
  switch (outfit) {
    case "open_shirt": return garment(p, 0.008, 1.27, 0.07); // white tee under the open shirt
    case "tee": return garment(p, 0.01, 1.275, 0.075);
    case "sweater": return garment(p, 0.016, 1.29, 0.066);
    case "hoodie": return garment(p, 0.026, 1.29, 0.08);
    case "blazer": return garment(p, 0.016, 1.28, 0.078);
    // Suit: the same tailored jacket as the blazer, with matching trousers (Legs).
    case "suit": return garment(p, 0.016, 1.28, 0.078);
    // Coat: a fine-knit roll-neck under the open coat (coatProfile).
    case "coat": return garment(p, 0.012, 1.31, 0.058);
    // Saree: a fitted, cropped blouse with a scoop neck; the skirt and pallu are separate (Saree).
    case "saree": return garment(p, 0.008, 1.245, 0.105, SAREE_BLOUSE_BOTTOM);
    case "tank": return garment(p, 0.008, 1.12, 0.175);
    // A-line, to just above the knee.
    case "dress": return smooth([[0, 0.0], [0.31, 0.0], [0.27, 0.3], [0.22, 0.5], [0.19, 0.62], [0.162, 0.74], [0.143, 0.85], [0.162, 0.99], [0.178, 1.06], [0.188, 1.125], [0, 1.125]]);
    // Satin slip to mid-thigh, low scoop neck.
    case "nightdress": return smooth([[0, 0.15], [0.235, 0.15], [0.205, 0.36], [0.186, 0.52], [0.182, 0.6], [0.158, 0.75], [0.141, 0.85], [0.16, 0.99], [0.176, 1.06], [0.18, 1.1], [0, 1.1]]);
    case "bikini": case "towel": case "sheet": return null;
    // Longline lace bra: from the ribs up over the bust.
    case "bralette": return garment(p, 0.005, LINGERIE_TOP, radiusAt(p, LINGERIE_TOP) + 0.005, 0.9);
    case "babydoll": return babydollProfile(p);
    case "bodysuit": return bodysuitProfile(p);
  }
}

/** Upper-arm sleeve length; long sleeves continue over the forearm. */
const SLEEVE: Record<Outfit, number> = {
  open_shirt: 0.3, tee: 0.13, sweater: 0.34, hoodie: 0.34, blazer: 0.34, suit: 0.34, coat: 0.34, saree: 0.1, tank: 0, dress: 0, nightdress: 0, bikini: 0,
  bralette: 0, babydoll: 0, bodysuit: 0, towel: 0, sheet: 0,
};
const LONG_SLEEVE: Outfit[] = ["sweater", "hoodie", "blazer", "suit", "coat"];
/** How far each top stands off the skin, so the bust is covered by the same garment. */
const COVER: Record<Outfit, number> = {
  open_shirt: 0.008, tee: 0.01, sweater: 0.016, hoodie: 0.026, blazer: 0.016, suit: 0.016, coat: 0.012, saree: 0.008, tank: 0.008, dress: 0.01, nightdress: 0.008, bikini: 0,
  bralette: 0.005, babydoll: 0.008, bodysuit: 0.01, towel: 0.016, sheet: 0.016,
};
/** Where the saree blouse ends: cropped, so a little midriff shows above the skirt. */
const SAREE_BLOUSE_BOTTOM = 0.93;

/**
 * Revolves a profile. Without sz it is a torso part: wider than deep, with the
 * body's front and back depth (depthAt). Limbs pass sx = sz = 1.
 */
type LatheOpts = {
  sx?: number;
  sz?: number;
  open?: number;
  /** Bust size (BUST radius): adds the bust to a torso layer. */
  bust?: number;
  /** Push-up bust shape (bra): see bustHeight. */
  push?: number;
  /** Extra shaping per vertex (legs: knee, calf). */
  warp?: (v: THREE.Vector3) => void;
  /** Body-space geometry: apply the proportions squash. Torso parts (no sz) always are. */
  body?: boolean;
};

function latheGeometry(profile: Profile, opts: LatheOpts = {}) {
  const { sx = TORSO_SX, sz, open = 0, bust = 0, push = 0, warp, body = sz === undefined } = opts;
  // LatheGeometry needs the profile bottom-to-top for outward normals.
  const pts = [...profile].sort((a, b) => a[1] - b[1]).map(([r, y]) => new THREE.Vector2(r, y));
  const g = open ? new THREE.LatheGeometry(pts, 64, open, Math.PI * 2 - open * 2) : new THREE.LatheGeometry(pts, 64);
  g.scale(sx, 1, 1);
  const p = g.attributes.position;
  const v = new THREE.Vector3();
  for (let i = 0; i < p.count; i++) {
    v.fromBufferAttribute(p, i);
    v.z *= sz ?? depthAt(v.y, v.z >= 0);
    if (bust && v.z > 0) addBust(v, bust, push);
    warp?.(v);
    p.setXYZ(i, v.x, body ? squashY(v.y) : v.y, v.z);
  }
  return smoothNormals(g);
}

function useLathe(profile: Profile, opts: LatheOpts = {}) {
  const { sx, sz, open, bust, push, warp, body } = opts;
  return useMemo(() => latheGeometry(profile, { sx, sz, open, bust, push, warp, body }), [profile, sx, sz, open, bust, push, warp, body]);
}

/** A thin strap or string between two points. */
function Segment({ from, to, radius, material }: { from: V3; to: V3; radius: number; material: THREE.Material }) {
  const { pos, quat, len } = useMemo(() => {
    const a = new THREE.Vector3(...from);
    const b = new THREE.Vector3(...to);
    const dir = b.clone().sub(a);
    return {
      pos: a.add(b).multiplyScalar(0.5).toArray() as V3,
      quat: new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0, 1, 0), dir.clone().normalize()).toArray() as Anchor["quat"],
      len: dir.length(),
    };
  }, [from, to]);
  return (
    <mesh position={pos} quaternion={quat} material={material}>
      <cylinderGeometry args={[radius, radius, len, 8]} />
    </mesh>
  );
}

/** A point on the front (side 1) or back (side -1) of the torso surface, lifted by off; bust follows the bust. */
function onTorso(p: Profile, x: number, y: number, off: number, side: 1 | -1 = 1, bust = 0, push = 0): V3 {
  const R = radiusAt(p, y);
  const k = Math.min(0.98, Math.abs(x) / (TORSO_SX * R));
  const z = depthAt(y, side > 0) * R * Math.sqrt(1 - k * k);
  return [x, squashY(y), side * (z + off) + (side > 0 ? bustHeight(x, y, bust, push) : 0)];
}

/** Belly button height (design space): just below the narrowest point of the waist. */
const NAVEL_Y = 0.78;

/**
 * Anime-style belly button painted on the skin: a soft shaded dimple with a
 * short vertical slit. (A real dent would be smaller than the torso mesh
 * spacing.) It lies on the surface, so tops and dresses cover it as usual.
 */
function Navel({ torso, skin, ramp }: { torso: Profile; skin: string; ramp: THREE.Texture }) {
  const { pos, tilt } = useMemo(() => {
    const above = onTorso(torso, 0, NAVEL_Y + 0.01, 0);
    const below = onTorso(torso, 0, NAVEL_Y - 0.01, 0);
    return { pos: onTorso(torso, 0, NAVEL_Y, 0.0006), tilt: Math.atan2(above[2] - below[2], above[1] - below[1]) };
  }, [torso]);
  const mats = useMemo(
    () =>
      // Mixed toward a muted rose-brown, not just darkened, so the shadow stays skin-coloured (not orange).
      [0.22, 0.5].map(
        (d) => new THREE.MeshToonMaterial({ color: mix(skin, "#7a4f4a", d), gradientMap: ramp, polygonOffset: true, polygonOffsetFactor: -2, polygonOffsetUnits: -2 }),
      ),
    [skin, ramp],
  );
  return (
    // Tilted so its up axis follows the belly's surface (front view stays facing out).
    <group position={pos} rotation={[tilt, 0, 0]}>
      <mesh scale={[0.0055, 0.0095, 1]} material={mats[0]}>
        <circleGeometry args={[1, 24]} />
      </mesh>
      <mesh position={[0, 0.0012, 0.0002]} scale={[0.0018, 0.0065, 1]} material={mats[1]}>
        <circleGeometry args={[1, 20]} />
      </mesh>
    </group>
  );
}

/** Thin straps or strings through a list of points. */
function Polyline({ points, radius, material }: { points: V3[]; radius: number; material: THREE.Material }) {
  return (
    <>
      {points.slice(1).map((to, i) => (
        <Segment key={i} from={points[i]} to={to} radius={radius} material={material} />
      ))}
    </>
  );
}

/** A closed loop round the torso at height y (trims, waistbands), following the bust. */
function aroundTorso(p: Profile, y: number, off: number, bust = 0, n = 48, push = 0): V3[] {
  const R = radiusAt(p, y) + off;
  return Array.from({ length: n + 1 }, (_, i) => {
    const a = (i / n) * Math.PI * 2;
    const v = new THREE.Vector3(TORSO_SX * R * Math.sin(a), y, R * Math.cos(a));
    v.z *= depthAt(y, v.z >= 0);
    if (bust && v.z > 0) addBust(v, bust, push);
    v.y = squashY(v.y);
    return v.toArray() as V3;
  });
}

/** Shoulder straps: up the front from the neckline, over the shoulder, down the back. */
function Straps({ torso, bust, x, top, off, radius, material, push = 0 }: { torso: Profile; bust: number; x: number; top: number; off: number; radius: number; material: THREE.Material; push?: number }) {
  return (
    <>
      {([-1, 1] as const).map((s) => {
        const sx = s * x;
        const peak = shoulderTop(torso, sx);
        const front = [top - 0.012, 1.17, peak - 0.04].map((y) => onTorso(torso, sx, y, off + radius, 1, bust, push));
        const back = [peak - 0.04, 1.17, top - 0.012].map((y) => onTorso(torso, sx, y, off + radius, -1));
        return <Polyline key={s} points={[...front, [sx, peak + off + radius, 0], ...back]} radius={radius} material={material} />;
      })}
    </>
  );
}

// ---- bust

/** Radius per bust size. The default build has no separate bust shape. */
const BUST: Record<Bust, number> = { "": 0, small: 0.046, medium: 0.056, large: 0.067 };

/**
 * The bust is part of the torso surface (and of every layer over it), not a
 * separate shape: a smooth bump on each side, gentle above so it flows out of
 * the chest, fuller below and ending in a soft fold. Sizes are in BUST radius r.
 */
function bustCentre(r: number, push = 0): [number, number] {
  // Push-up: a little closer together and higher.
  return [0.07 + r * 0.28 - 0.013 * push, 1.104 - r * 0.32 + 0.006 * push];
}

/**
 * How far the bust stands out from the chest at (x, y). push (0..1) is the
 * push-up shape of a plunge bra: the inner sides grow fuller until the two
 * sides meet at the midline in a soft V (the cleavage), and the upper slope
 * is rounder.
 */
function bustHeight(x: number, y: number, r: number, push = 0): number {
  if (!r) return 0;
  const [cx, cy] = bustCentre(r, push);
  // Push-up: the two sides meet in a rounded valley (a soft cleavage shadow), not a sharp V.
  const ax = push ? Math.hypot(x, 0.012 * push) : Math.abs(x);
  // The fuller inner side (which makes the cleavage) fades out above the bust, so the chest stays smooth.
  const inner = ax < cx ? 1 + 0.55 * push * (1 - THREE.MathUtils.smoothstep(y, cy + 0.1 * r, cy + 1.1 * r)) : 1;
  const dx = (ax - cx) / (r * 1.32 * inner);
  const dy = (y - cy) / (y > cy ? r * 2.3 : r * 1.08);
  const d2 = dx * dx + dy * dy;
  if (d2 >= 1) return 0;
  // Above: eases into the chest. Below: rounder, so the lower curve meets the ribs in a fold.
  return r * 0.74 * (1 + 0.08 * push) * Math.pow(1 - d2, y > cy ? 2 - 0.4 * push : 1.15);
}

/**
 * A little fullness to the side: how far a bust point moves outward. With
 * push-up it fades out at the midline, so the cleavage stays closed and the
 * cups meet at the centre.
 */
function bustSideShift(x: number, h: number, push = 0) {
  return Math.sign(x) * h * 0.22 * (push ? THREE.MathUtils.smoothstep(Math.abs(x), 0, 0.035) : 1);
}

function addBust(v: THREE.Vector3, r: number, push = 0) {
  const h = bustHeight(v.x, v.y, r, push);
  if (!h) return;
  v.z += h;
  v.x += bustSideShift(v.x, h, push);
}

/** Where the cups end below: the bust's lower fold, where the band starts. */
function underBustY(r: number, push = 0) {
  return bustCentre(r, push)[1] - r * 1.08 * 0.97;
}

/** A point on the bust surface (skin plus `off`), in body space. */
function bustSurface(torso: Profile, r: number, x: number, y: number, off: number, push = 0): V3 {
  const [px, py, pz] = onTorso(torso, x, y, off, 1, r, push);
  return [px + bustSideShift(x, bustHeight(x, y, r, push), push), py, pz];
}

/** Catmull-Rom through a [t, value] table (smooth, no corners at the points). */
function curveAt(pts: [number, number][], t: number): number {
  if (t <= pts[0][0]) return pts[0][1];
  if (t >= pts[pts.length - 1][0]) return pts[pts.length - 1][1];
  let i = 1;
  while (t > pts[i][0]) i++;
  const d = (k: number) => pts[Math.max(0, Math.min(pts.length - 1, k))][1];
  const u = (t - pts[i - 1][0]) / (pts[i][0] - pts[i - 1][0]);
  const [p0, p1, p2, p3] = [d(i - 2), d(i - 1), d(i), d(i + 1)];
  return 0.5 * (2 * p1 + (p2 - p0) * u + (2 * p0 - 5 * p1 + 4 * p2 - p3) * u * u + (3 * p1 - p0 - 3 * p2 + p3) * u * u * u);
}

/**
 * Plunge cup top edge, across the cup (0 at the centre gore, 1 at the side),
 * in bust radii above the bust centre: low and narrow at the centre, rising
 * to the strap at the outer top, then easing down round the side.
 */
const CUP_TOP: [number, number][] = [[0, -0.3], [0.2, 0.12], [0.5, 0.8], [0.75, 1.08], [0.9, 0.95], [1, 0.55]];
const CUP_STRAP_U = 0.78;
// The cups meet at the midline (the centre gore).
const cupX = (r: number, push: number, u: number) => (bustCentre(r, push)[0] + r * 1.22) * u;

/**
 * A plunge bra cup laid on the (pushed-up) bust: from the band up to the
 * curved top edge, slightly moulded (fuller in the middle) so it reads as a
 * padded cup, with its top edge turned back to the skin for a clean thickness.
 */
function cupGeometry(torso: Profile, r: number, side: 1 | -1, push: number) {
  const [, cy] = bustCentre(r, push);
  const bottom = underBustY(r, push) - 0.002;
  const n = 30;
  const m = 22;
  const pos: number[] = [];
  const idx: number[] = [];
  for (let j = 0; j <= m + 1; j++) {
    const lip = j === m + 1;
    const v = Math.min(j, m) / m;
    for (let i = 0; i <= n; i++) {
      const u = i / n;
      const top = cy + r * curveAt(CUP_TOP, u);
      const y = bottom + (top - bottom) * v;
      // Moulded: fuller over the middle of the cup. A little extra clearance at the centre and the
      // outer side, where the skin is concave and its flat facets sit outside the true surface.
      const clear = 0.0022 * (1 - THREE.MathUtils.smoothstep(u, 0, 0.18)) + 0.0018 * THREE.MathUtils.smoothstep(u, 0.8, 1);
      const off = lip ? 0.0008 : 0.0035 + clear + 0.0025 * Math.sin(Math.PI * v) * Math.sin(Math.PI * Math.min(1, u * 1.1));
      pos.push(...bustSurface(torso, r, side * cupX(r, push, u), y, off, push));
    }
  }
  for (let j = 0; j <= m; j++) {
    for (let i = 0; i < n; i++) {
      const a = j * (n + 1) + i;
      const b = a + 1;
      const c = a + n + 1;
      const d = c + 1;
      // Mirrored cups need the opposite winding to keep their normals outward.
      if (side > 0) idx.push(a, b, c, b, d, c);
      else idx.push(a, c, b, b, c, d);
    }
  }
  const g = new THREE.BufferGeometry();
  g.setAttribute("position", new THREE.Float32BufferAttribute(pos, 3));
  g.setIndex(idx);
  return smoothNormals(g);
}

/** Where a bra strap leaves the top of a cup. */
function cupStrapPoint(torso: Profile, r: number, side: 1 | -1, push: number, off: number): V3 {
  const [, cy] = bustCentre(r, push);
  return bustSurface(torso, r, side * cupX(r, push, CUP_STRAP_U), cy + r * curveAt(CUP_TOP, CUP_STRAP_U) - 0.004, off, push);
}

/**
 * The cleavage shadow above the centre gore: a short strip on the skin, darkest
 * at the bottom centre and fading out upwards and to the sides (vertex colours
 * on the skin's own toon material, so it lights exactly like the skin).
 */
function cleavageGeometry(torso: Profile, r: number, push: number) {
  const [, cy] = bustCentre(r, push);
  const y0 = cy + r * curveAt(CUP_TOP, 0) - 0.004;
  const y1 = cy + r * 1.5;
  const n = 12;
  const m = 16;
  const pos: number[] = [];
  const col: number[] = [];
  const idx: number[] = [];
  const shadow = new THREE.Color("#b98a7e");
  const c = new THREE.Color();
  for (let j = 0; j <= m; j++) {
    const v = j / m;
    const y = y0 + (y1 - y0) * v;
    const half = 0.011 * (1 - 0.7 * v);
    for (let i = 0; i <= n; i++) {
      const u = (i / n) * 2 - 1;
      // Clear of the skin mesh, whose flat facets sit slightly outside the true surface in this concave valley.
      pos.push(...bustSurface(torso, r, u * half, y, 0.0022, push));
      // Strongest along the centre line and low down, gone at the edges and the top.
      const k = (1 - u * u) ** 3 * (1 - THREE.MathUtils.smoothstep(v, 0.25, 1)) * 0.7;
      c.setRGB(1, 1, 1).lerp(shadow, k);
      col.push(c.r, c.g, c.b);
    }
  }
  for (let j = 0; j < m; j++) {
    for (let i = 0; i < n; i++) {
      const a = j * (n + 1) + i;
      idx.push(a, a + 1, a + n + 1, a + 1, a + n + 2, a + n + 1);
    }
  }
  const g = new THREE.BufferGeometry();
  g.setAttribute("position", new THREE.Float32BufferAttribute(pos, 3));
  g.setAttribute("color", new THREE.Float32BufferAttribute(col, 3));
  g.setIndex(idx);
  return smoothNormals(g);
}

function Cleavage({ torso, r, push, skin, ramp }: { torso: Profile; r: number; push: number; skin: string; ramp: THREE.Texture }) {
  const geo = useMemo(() => cleavageGeometry(torso, r, push), [torso, r, push]);
  const mat = useMemo(
    () => new THREE.MeshToonMaterial({ color: skin, gradientMap: ramp, vertexColors: true, polygonOffset: true, polygonOffsetFactor: -2, polygonOffsetUnits: -2 }),
    [skin, ramp],
  );
  return <mesh geometry={geo} material={mat} />;
}


function PubicShade({
  torso,
  skin,
}: {
  torso: Profile;
  skin: string;
}) {
  const geometry = useMemo(() => {
    const shape = new THREE.Shape();

    shape.moveTo(-0.045, 0.025);
    shape.quadraticCurveTo(-0.02, 0.035, 0, 0.025);
    shape.quadraticCurveTo(0.02, 0.035, 0.045, 0.025);
    shape.quadraticCurveTo(0.035, -0.005, 0.015, -0.03);
    shape.quadraticCurveTo(0, -0.04, -0.015, -0.03);
    shape.quadraticCurveTo(-0.035, -0.005, -0.045, 0.025);

    const g = new THREE.ShapeGeometry(shape, 24);
    const p = g.attributes.position;

    const uv = g.attributes.uv;

for (let i = 0; i < p.count; i++) {
  const x = p.getX(i);
  const y = p.getY(i);

  uv.setXY(
    i,
    (x + 0.05) / 0.1,
    (y + 0.05) / 0.1
  );
}

uv.needsUpdate = true;

    for (let i = 0; i < p.count; i++) {
      const x = p.getX(i);
      const y = p.getY(i);

      const pos = onTorso(
        torso,
        x,
        0.455 + y,
        0.002,
        1,
        0,
        0
      );

      p.setXYZ(i, ...pos);
    }

    g.computeVertexNormals();
    return g;
  }, [torso]);

  const texture = useMemo(() => {
    return canvasTexture(128, 128, (ctx) => {
      const gradient = ctx.createRadialGradient(
        64, 62, 5,
        64, 62, 60
      );

    gradient.addColorStop(0, "rgba(75, 43, 37, 0.75)");
gradient.addColorStop(0.55, "rgba(85, 51, 43, 0.42)");
gradient.addColorStop(1, "rgba(85, 51, 43, 0)");

      ctx.fillStyle = gradient;
      ctx.fillRect(0, 0, 128, 128);

      // Very subtle texture strokes
      ctx.strokeStyle = "rgba(65, 40, 34, 0.22)";
      ctx.lineWidth = 1;

      for (let i = 0; i < 32; i++) {
        const x = 40 + Math.random() * 48;
        const y = 38 + Math.random() * 48;

        ctx.beginPath();
        ctx.moveTo(x, y);
        ctx.lineTo(x + (Math.random() - 0.5) * 3, y + 3);
        ctx.stroke();
      }
    });
  }, []);

  // const material = useMemo(
  //   () =>
  //     new THREE.MeshBasicMaterial({
  //       map: texture,
  //       transparent: true,
  //       depthWrite: false,
  //       side: THREE.DoubleSide,
  //       polygonOffset: true,
  //       polygonOffsetFactor: -3,
  //     }),
  //   [texture]
  // );

const material = useMemo(
  () =>
    new THREE.MeshBasicMaterial({
      map: texture,
      transparent: true,
      opacity: 1,
      depthWrite: false,
      side: THREE.DoubleSide,
      polygonOffset: true,
      polygonOffsetFactor: -3,
    }),
  [texture]
);
  return <mesh geometry={geometry} material={material} renderOrder={3} />;
}


function SkinDetails({
  torso,
  r,
  skin,
}: {
  torso: Profile;
  r: number;
  skin: string;
}) {
  const [cx, cy] = bustCentre(r, 1);

  const detailMat = useMemo(
    () =>
      new THREE.MeshToonMaterial({
        color: shade(skin, -0.12),
        transparent: true,
        opacity: 0.55,
      }),
    [skin],
  );

  const centerMat = useMemo(
    () =>
      new THREE.MeshToonMaterial({
        color: shade(skin, -0.22),
        transparent: true,
        opacity: 0.65,
      }),
    [skin],
  );

  return (
    <>
      {([-1, 1] as const).map((side) => {
        const [x, y, z] = bustSurface(
          torso,
          r,
          side * cx,
          cy,
          0.0018,
          1,
        );

        return (
          <group key={side} position={[x, y, z]}>
            {/* Soft, skin-toned contour */}
            <mesh scale={[r * 0.13, r * 0.10, 0.001]}>
              <sphereGeometry args={[1, 24, 16]} />
              <primitive object={detailMat} attach="material" />
            </mesh>

            {/* Small central contour */}
            <mesh position={[0, 0, 0.001]} scale={[r * 0.035, r * 0.035, 0.001]}>
              <sphereGeometry args={[1, 20, 16]} />
              <primitive object={centerMat} attach="material" />
            </mesh>
          </group>
        );
      })}
    </>
  );
}

/** Plunge bra cups, laid on the bust surface so they cannot gap or clip. */
function Cups({ torso, r, push, material, line }: { torso: Profile; r: number; push: number; material: THREE.Material; line: string }) {
  const geo = useMemo(() => ({ [-1]: cupGeometry(torso, r, -1, push), [1]: cupGeometry(torso, r, 1, push) }), [torso, r, push]);
  return (
    <>
      {([-1, 1] as const).map((s) => (
        <mesh key={s} geometry={geo[s]} material={material}>
          <Outlines thickness={LINE} color={line} />
        </mesh>
      ))}
    </>
  );
}

// ---- legs (full-body view)

/** One leg, hip to ankle: [radius, height]. */
// Thigh full to mid-thigh, then tapering into the knee (convex, not a straight
// cone); narrow below the knee, calf widest a third of the way to the ankle,
// long taper to a slim ankle that flares into the heel.
const LEG: Profile = [
  [0, -0.69], [0.022, -0.684], [0.025, -0.66], [0.027, -0.632], [0.029, -0.6], [0.035, -0.55], [0.045, -0.46], [0.053, -0.38], [0.057, -0.3], [0.055, -0.24],
  [0.05, -0.18], [0.048, -0.14], [0.05, -0.1], [0.056, -0.05], [0.067, 0.02], [0.08, 0.1], [0.09, 0.2], [0.095, 0.29], [0.097, 0.36], [0.097, 0.41], [0.08, 0.455], [0, 0.472],
];

const bell = (y: number, c: number, w: number) => Math.exp(-(((y - c) / w) ** 2));
/** Extra fullness at the front of the thigh top (hip flexors). */
const thighFront = (y: number) => 0.008 * bell(y, 0.4, 0.055);
/**
 * Flattening of the inner thigh, where the thighs press against each other.
 * Fitted so the inner contours meet just below the crotch, open into a narrow
 * gap in the lower thigh (about 0.025 across at most, enough to read past the
 * outlines), then nearly close at the knees: the natural rhythm, not one
 * straight slit and not a forced gap. The outer silhouette is unchanged.
 */
const innerThigh = (y: number) => 0.006 * bell(y, 0.12, 0.1) + 0.025 * bell(y, 0.25, 0.2) + 0.004 * bell(y, 0.4, 0.06);
/** Squared, clipped cosine: a direction weight that fades out smoothly (no crease at 90°). */
const toward = (c: number) => (c > 0 ? c * c : 0);

/**
 * How far the leg surface stands out from the round profile in a direction
 * (x, z from the leg's centre; s = side, so inner and outer are mirrored).
 * Front: thigh, kneecap, flat shin. Back: hamstrings, hollow behind the knee,
 * calf, Achilles. Inner: thigh gap, the bulge above the knee, the low inner
 * calf, the ankle bone. Outer: the outer thigh sweep, the higher outer calf.
 */
function legBulge(y: number, x: number, z: number, s: number) {
  const h = Math.hypot(x, z) || 1;
  const front = toward(z / h);
  const back = toward(-z / h);
  const outer = toward((s * x) / h);
  const inner = toward((-s * x) / h);
  return (
    front * (0.007 * bell(y, -0.115, 0.035) + 0.007 * bell(y, 0.16, 0.14) + thighFront(y) - 0.003 * bell(y, -0.42, 0.1)) +
    back * (0.015 * bell(y, -0.29, 0.09) + 0.005 * bell(y, 0.3, 0.1) - 0.004 * bell(y, -0.13, 0.035) - 0.005 * bell(y, -0.58, 0.05)) +
    inner * (0.006 * bell(y, -0.05, 0.05) + 0.005 * bell(y, -0.34, 0.07) - innerThigh(y) + 0.002 * bell(y, -0.618, 0.016)) +
    outer * (0.005 * bell(y, 0.22, 0.14) + 0.004 * bell(y, -0.25, 0.06) - 0.002 * bell(y, -0.12, 0.04) + 0.002 * bell(y, -0.628, 0.016)) -
    front * groinTuck(y, LEG_X - legLean(y) + s * x)
  );
}

/**
 * The front of the thigh top tucks under the lower belly along the groin
 * crease, which runs diagonally from the crotch up towards the hip (X =
 * distance from the body's midline). Without it each thigh ended in a rounded
 * rim standing in front of the pelvis: a horizontal line across both thighs
 * wherever high-cut briefs leave the skin bare.
 */
function groinTuck(y: number, X: number) {
  const crease = 0.392 + 0.4 * Math.abs(X);
  return 0.028 * THREE.MathUtils.smoothstep(y, crease - 0.012, crease + 0.02);
}

/** Inward shift of the leg's centre: the thighs angle in from the hips to the knees, the shins come back out a little. */
const legLean = (y: number) => 0.016 * (1 - THREE.MathUtils.smoothstep(y, -0.12, 0.4)) - 0.005 * (1 - THREE.MathUtils.smoothstep(y, -0.62, -0.12));

/** Shapes a leg lathe for one side (see legBulge, legLean). */
const legWarp = (s: 1 | -1) => (v: THREE.Vector3) => {
  const h = Math.hypot(v.x, v.z);
  if (h > 1e-6) {
    const d = legBulge(v.y, v.x, v.z, s);
    v.x += (v.x / h) * d;
    v.z += (v.z / h) * d;
  }
  v.x -= s * legLean(v.y);
};
const LEG_WARP = { 1: legWarp(1), [-1]: legWarp(-1) } as Record<1 | -1, (v: THREE.Vector3) => void>;
const LEG_X = 0.092;
/** Floor height in the full-body view (the scene puts the contact shadow here). */
const GROUND_DESIGN = -0.7;
/** Floor height after the proportions squash; the scene puts the contact shadow here. */
export const GROUND = squashY(GROUND_DESIGN);

function legProfile(figure: Figure): Profile {
  const hip = HIPS[figure];
  // Fuller than the bare profile, to match the torso width (TORSO_SX); more at the thigh.
  return smooth(LEG.map(([r, y]) => [r * (1.04 + 0.05 * THREE.MathUtils.smoothstep(y, -0.2, 0.3)) * (1 + (hip - 1) * THREE.MathUtils.smoothstep(y, -0.2, 0.3)), y]));
}

/**
 * Torso warp for the full-body view: the lower torso is a smooth maximum of
 * the pelvis and the thighs, so the skin flows from hip to thigh with a soft
 * fillet instead of two meshes meeting in a crease (whose rim showed as a line
 * wherever the briefs leave the hips bare). Lower down, the torso's closed
 * bottom sinks just inside the thighs, out of sight.
 */
function blendHips(leg: Profile) {
  return (v: THREE.Vector3) => {
    if (v.y > 0.52) return;
    const k = THREE.MathUtils.smoothstep(v.y, 0.385, 0.415);
    wrapThighs(v, leg, -0.004 + 0.005 * k, 0.006 * k);
  };
}

type Bottom = { kind: "jeans" | "trousers" | "shorts" | "brief"; color: string; plain?: boolean };
/** What she wears below the top in the full-body view. Dresses need nothing. */
function bottomFor(outfit: Outfit, color: string): Bottom | null {
  switch (outfit) {
    case "open_shirt": case "tee": case "sweater": case "hoodie": return { kind: "jeans", color: "#41557a" };
    case "blazer": return { kind: "trousers", color: "#2c2c34" };
    case "coat": return { kind: "trousers", color: "#2c2c34" };
    // A suit's trousers match the jacket.
    case "suit": return { kind: "trousers", color };
    case "tank": return { kind: "shorts", color: "#6f8fb8" };
    case "bikini": case "bralette": case "babydoll": return { kind: "brief", color };
    // The bodysuit's seat: briefs without the striped waistband, under its body.
    case "bodysuit": return { kind: "brief", color, plain: true };
    default: return null;
  }
}
/** Shoe colour, or null for bare feet. */
function shoesFor(outfit: Outfit): string | null {
  if (LINGERIE.includes(outfit) || outfit === "nightdress" || outfit === "towel" || outfit === "sheet") return null;
  if (outfit === "saree") return "#c9a26b"; // gold flats
  if (outfit === "coat") return "#3b2a24"; // brown boots
  return outfit === "dress" || outfit === "blazer" || outfit === "suit" ? "#2a2326" : "#f2f2f2";
}

/**
 * Where a thigh stands out further than the pelvis (the top of the legs, under
 * the leg openings), push the point out onto the thigh so fabric covers it.
 */
function wrapThighs(v: THREE.Vector3, leg: Profile, off: number, soft = 0) {
  const r = radiusAt(leg, v.y);
  for (const s of [-1, 1]) {
    const cx = s * (LEG_X - legLean(v.y));
    const dx = v.x - cx;
    const d = Math.hypot(dx, v.z);
    if (d < 1e-6) continue;
    const want = r + legBulge(v.y, dx, v.z, s) + off;
    // soft: a smooth maximum, so stretched fabric bridges the crease between
    // belly and thigh instead of following it into a sharp fold.
    const to = soft ? (d + want + Math.sqrt((d - want) ** 2 + soft * soft)) / 2 : Math.max(d, want);
    if (to > d) {
      v.x = cx + (dx / d) * to;
      v.z = (v.z / d) * to;
    }
  }
}

/**
 * Front leg opening of the briefs, 0 at the crotch to 1 at the hip, by |sin|
 * of the angle round the body. A hyperbola: a narrow gusset with a rounded
 * bottom, then long, nearly straight high-cut edges up to the hip bones.
 */
const GUSSET = 0.13;
const legOpening = (side: number) => {
  const w = THREE.MathUtils.clamp((side - 0.03) / 0.97, 0, 1);
  return (Math.hypot(w, GUSSET) - GUSSET) / (Math.hypot(1, GUSSET) - GUSSET);
};

/**
 * Briefs: a high-cut brief with a wide striped waistband. The waistband sits
 * high on the hips and dips in a deep U at the front (and less at the back);
 * the leg openings run from under its lower edge at the hips to the gusset.
 */
const BRIEF_SIDE_TOP = 0.7;
const BRIEF_FRONT_DIP = 0.08;
const BRIEF_BACK_DIP = 0.035;
/** The waistband: this many parallel elastic stripes, each this tall. */
const WAIST_BANDS = 4;
const WAIST_BAND_H = 0.0105;
/** How far stretched brief fabric bridges the hollow between belly and thigh (smooth-max width). */
const BRIDGE = 0.01;

/**
 * Bikini briefs (trim) or the seat of trousers/shorts (top, sideHem), fitted
 * to the pelvis and the top of the thighs as one surface. With trim, every
 * edge turns back to the layer below, so the fabric shows a clean edge with a
 * little thickness instead of a paper-thin sheet. `strip` (0..WAIST_BANDS-1)
 * builds one stripe of the briefs' waistband instead, from the top down.
 */
function briefGeometry(torso: Profile, leg: Profile, top: number, off: number, sideHem: number, hemOff = off, trim = false, strip = -1) {
  const waistband = strip >= 0;
  // A closed seat reaches just under the torso, which shows between the legs now that the thighs part.
  const crotch = Math.min(...torso.filter(([r]) => r > 0).map(([, y]) => y)) + (sideHem > 0 ? 0.005 : -0.004);
  const seg = 128;
  const rows = waistband ? 4 : 56; // fine enough to follow the thigh curve without dipping between rows
  const pos: number[] = [];
  const idx: number[] = [];
  const point = (a: number, y: number, o: number, soft: number) => {
    const c = Math.cos(a);
    const R = radiusAt(torso, y) + o;
    const v = new THREE.Vector3(TORSO_SX * R * Math.sin(a), y, R * c * depthAt(y, c >= 0));
    // Near a closed seat's hem the fabric meets the trouser legs flush (hemOff), so there is no ledge.
    wrapThighs(v, leg, o + (hemOff - off) * (1 - THREE.MathUtils.smoothstep(y - crotch, 0.005, 0.05)), soft);
    return v;
  };
  /** Bottom and top of the fabric at an angle round the body. */
  const range = (a: number): [number, number] => {
    const c = Math.cos(a);
    const front = c >= 0;
    const side = Math.abs(Math.sin(a)); // 0 front and back, 1 at the hips
    if (!trim) {
      // sideHem at or below the crotch gives a closed seat (trousers, shorts).
      const band = top - (front ? 0.03 : 0.01) * c * c;
      return [sideHem <= crotch ? crotch : crotch + (sideHem - crotch) * Math.pow(side, front ? 1.5 : 2.2), band];
    }
    const bandTop = BRIEF_SIDE_TOP - (front ? BRIEF_FRONT_DIP : BRIEF_BACK_DIP) * c * c;
    if (waistband) return [bandTop - (strip + 1) * WAIST_BAND_H, bandTop - strip * WAIST_BAND_H];
    // The body runs a little way up under the waistband, and its leg openings disappear under it at the hips.
    const bandBottom = bandTop - WAIST_BANDS * WAIST_BAND_H;
    return [crotch + (bandBottom + 0.003 - crotch) * (front ? legOpening(side) : Math.pow(side, 2.2)), bandBottom + 0.006];
  };
  // Edge rows (trim): same height as the edge, turned back to the layer below.
  const first = trim ? -1 : 0;
  const last = trim ? rows + 1 : rows;
  for (let j = first; j <= last; j++) {
    const t = THREE.MathUtils.clamp(j / rows, 0, 1);
    const lip = trim && (j === first || j === last);
    // Waistband stripes: rounded across (raised in the middle) so each reads as an elastic band;
    // the outer edges of the band go back to the skin, the seams between stripes to a shallow groove.
    const outerLip = (strip === 0 && j === last) || (strip === WAIST_BANDS - 1 && j === first);
    for (let i = 0; i <= seg; i++) {
      const a = (i / seg) * Math.PI * 2;
      const c = Math.cos(a);
      const [lo, hi] = range(a);
      // Fabric volume: the front panel stands off a touch more in its middle, so it reads as cloth, not paint.
      const fill = trim && !waistband && c > 0 ? 0.0016 * c * c * Math.sin(Math.PI * t) : 0;
      const o = waistband
        ? lip ? (outerLip ? 0.0008 : off + 0.0008) : off + 0.0016 + 0.0012 * Math.sin(Math.PI * t)
        : lip ? 0.0008 : off + fill + (trim ? 0.0006 * (1 - THREE.MathUtils.smoothstep(t, 0.03, 0.1)) : 0);
      const v = point(a, lo + (hi - lo) * t, o, trim && !lip && !waistband ? BRIDGE : 0);
      pos.push(v.x, v.y, v.z);
    }
  }
  for (let j = 0; j < last - first; j++) {
    for (let i = 0; i < seg; i++) {
      const a = j * (seg + 1) + i;
      const c = a + seg + 1;
      idx.push(a, a + 1, c, a + 1, c + 1, c);
    }
  }
  const g = new THREE.BufferGeometry();
  g.setAttribute("position", new THREE.Float32BufferAttribute(pos, 3));
  g.setIndex(idx);
  return smoothNormals(squashPositions(g));
}

/** Piecewise-linear lookup in a [t, value] table. */
function table(t: number, pts: [number, number][]) {
  if (t <= pts[0][0]) return pts[0][1];
  for (let i = 1; i < pts.length; i++) {
    const [t1, v1] = pts[i];
    if (t <= t1) {
      const [t0, v0] = pts[i - 1];
      return v0 + ((v1 - v0) * (t - t0)) / (t1 - t0);
    }
  }
  return pts[pts.length - 1][1];
}

/**
 * A foot in leg-local space, heel under the ankle and toes forward: flat sole,
 * high instep, narrow heel, wide ball, an arch on the inner side and a toe line
 * that slopes back from the big toe. `inflate` grows it into a shoe (no arch).
 */
function footGeometry(s: 1 | -1, inflate = 0) {
  const n = 56;
  const m = 36;
  const z0 = -0.047 - inflate;
  const z1 = 0.192 + inflate;
  const sole = GROUND_DESIGN + (inflate ? 0 : 0.003);
  const ankleX = -s * legLean(GROUND_DESIGN);
  const top: [number, number][] = [[0, -0.652], [0.2, -0.636], [0.36, -0.642], [0.58, -0.654], [0.78, -0.664], [1, -0.668]];
  const half: [number, number][] = [[0, 0.025], [0.2, 0.029], [0.45, 0.03], [0.7, 0.038], [0.86, 0.037], [1, 0.031]];
  const pos: number[] = [];
  const idx: number[] = [];
  for (let i = 0; i <= n; i++) {
    const t = i / n;
    // Rounded heel and toe: the section shrinks to a point with a vertical tangent.
    const heel = Math.max(0, (0.13 - t) / 0.13);
    const toe = Math.max(0, (t - 0.84) / 0.16);
    const env = Math.sqrt(Math.max(0, 1 - heel * heel)) * Math.sqrt(Math.max(0, 1 - toe * toe));
    // The toes round off in height over a shorter run than in width, so the tip is blunt, not a wedge.
    const toeH = Math.max(0, (t - 0.9) / 0.1);
    const envH = Math.sqrt(Math.max(0, 1 - heel * heel)) * Math.sqrt(Math.max(0, 1 - toeH * toeH));
    const lo = sole + 0.0025 * THREE.MathUtils.smoothstep(t, 0.82, 1); // toes lift off the floor a little
    const hi = table(t, top) + inflate;
    const c = (hi + lo) / 2;
    const a = ((hi - lo) / 2) * envH;
    const w = (table(t, half) + inflate) * env;
    // Toes lean toward the big toe.
    const cx = ankleX - s * 0.006 * THREE.MathUtils.smoothstep(t, 0.6, 1);
    for (let j = 0; j < m; j++) {
      const f = (j / m) * Math.PI * 2;
      const sn = Math.sin(f);
      const cs = Math.cos(f);
      const x = w * Math.sign(sn) * Math.pow(Math.abs(sn), 0.85);
      // Rounded on top, flat underneath.
      let y = cs >= 0 ? c + a * Math.pow(cs, 0.9) : c - a * Math.pow(-cs, 0.4);
      const inner = Math.max(0, -s * sn);
      const outer = Math.max(0, s * sn);
      if (!inflate && cs < 0) y += 0.009 * bell(t, 0.46, 0.13) * inner * inner;
      // The little toes stop short of the big toe.
      const z = z0 + (z1 - z0) * t - 0.014 * THREE.MathUtils.smoothstep(t, 0.72, 1) * outer * outer;
      pos.push(cx + x, y, z);
    }
  }
  for (let i = 0; i < n; i++) {
    for (let j = 0; j < m; j++) {
      const a = i * m + j;
      const b = i * m + ((j + 1) % m);
      const c = a + m;
      const d = b + m;
      idx.push(a, c, b, b, c, d);
    }
  }
  const g = new THREE.BufferGeometry();
  g.setAttribute("position", new THREE.Float32BufferAttribute(pos, 3));
  g.setIndex(idx);
  squashPositions(g);
  g.computeVertexNormals();
  return g;
}

function Legs({ figure, torso, outfit, outfitColor, bare, skin, skinLine, ramp }: {
  figure: Figure;
  torso: Profile;
  outfit: Outfit;
  outfitColor: string;
  /** No briefs drawn (a skin-tone bikini, see isBare). */
  bare?: boolean;
  skin: THREE.Material;
  skinLine: string;
  ramp: THREE.Texture;
}) {
  const legP = useMemo(() => legProfile(figure), [figure]);
  // Each side is its own geometry: inner and outer contours are mirrored.
  const legR = useLathe(legP, { sx: 1, sz: 1, warp: LEG_WARP[1], body: true });
  const legL = useLathe(legP, { sx: 1, sz: 1, warp: LEG_WARP[-1], body: true });
  const bottom = bare ? null : bottomFor(outfit, outfitColor);
  const legTo = bottom?.kind === "shorts" ? 0.2 : bottom?.kind === "brief" || !bottom ? 1 : -0.6;
  const pantP = useMemo(() => legP.filter(([r, y]) => y >= legTo && r > 0).map(([r, y]) => [r + 0.007, y] as [number, number]), [legP, legTo]);
  const pantR = useLathe(pantP, { sx: 1, sz: 1, warp: LEG_WARP[1], body: true });
  const pantL = useLathe(pantP, { sx: 1, sz: 1, warp: LEG_WARP[-1], body: true });
  const feet = useMemo(() => ({ 1: footGeometry(1), [-1]: footGeometry(-1) }) as Record<1 | -1, THREE.BufferGeometry>, []);
  const shoes = useMemo(() => ({ 1: footGeometry(1, 0.006), [-1]: footGeometry(-1, 0.006) }) as Record<1 | -1, THREE.BufferGeometry>, []);
  // From the crotch up: briefs to just below the hip bones, trousers to a low waist.
  const seat = useMemo(
    () => (bottom?.kind === "brief" ? briefGeometry(torso, legP, 0, 0.005, BRIEF_SIDE_TOP, 0.005, true) : briefGeometry(torso, legP, 0.66, 0.011, 0, 0.0075)),
    [torso, legP, bottom?.kind],
  );
  // The briefs' waistband: parallel elastic bands over the top edge, each its own strip with its own outline.
  const banded = bottom?.kind === "brief" && !bottom.plain;
  const waistband = useMemo(
    () => (banded ? Array.from({ length: WAIST_BANDS }, (_, k) => briefGeometry(torso, legP, 0, 0.005, BRIEF_SIDE_TOP, 0.005, true, k)) : []),
    [torso, legP, banded],
  );
  const bottomColor = bottom?.color;
  // Briefs shade with soft band edges, like skin: stretched fabric over gentle curves, no blotchy hard bands.
  const briefRamp = useToonRamp([110, 190, 255], 0.05);
  const bottomRamp = bottom?.kind === "brief" ? briefRamp : ramp;
  const mat = useMemo(() => (bottomColor ? new THREE.MeshToonMaterial({ color: bottomColor, gradientMap: bottomRamp, side: THREE.DoubleSide }) : null), [bottomColor, bottomRamp]);
  const line = bottom ? shade(bottom.color, -0.42) : skinLine;
  const shoe = shoesFor(outfit);
  return (
    <group>
      {([-1, 1] as const).map((s) => (
        <group key={s} position={[s * LEG_X, 0, 0]} rotation={[0, 0, 0]}>
          <mesh geometry={s === 1 ? legR : legL} material={skin}>
            <Outlines thickness={LINE} color={skinLine} />
          </mesh>
          {mat && legTo < 1 && (
            <mesh geometry={s === 1 ? pantR : pantL} material={mat}>
              <Outlines thickness={LINE} color={line} />
            </mesh>
          )}
          {/* Feet turn out a little, as in a relaxed stance. */}
          <group rotation={[0, s * 0.1, 0]}>
            <mesh geometry={feet[s]} material={skin}>
              <Outlines thickness={LINE} color={skinLine} />
            </mesh>
            {shoe && (
              <mesh geometry={shoes[s]}>
                <meshToonMaterial color={shoe} gradientMap={ramp} />
                <Outlines thickness={LINE} color={shade(shoe, -0.4)} />
              </mesh>
            )}
          </group>
        </group>
      ))}
      {mat && (
        <mesh geometry={seat} material={mat}>
          <Outlines thickness={LINE} color={line} />
        </mesh>
      )}
      {mat &&
        waistband.map((g, k) => (
          <mesh key={k} geometry={g} material={mat}>
            <Outlines thickness={LINE * 0.6} color={line} />
          </mesh>
        ))}
    </group>
  );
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

// Arms hang a little away from the body, so the waist and hips show between them.
const rest = (s: 1 | -1): ArmPose => ({ sx: 0.05, sz: s * 0.17, ex: -0.12, ez: 0, wx: 0, wy: 0, wz: 0, fingers: "relax" });

/** Gesture poses, tuned for the 3/4 body turn. */
const POSES = {
  wave: (s: 1 | -1): ArmPose => ({ sx: -1.2, sz: s * 0.35, ex: -1.92, ez: s * 0.125, wx: 0, wy: s * 1.5, wz: 0, fingers: "open", wave: true }),
  cheek: (s: 1 | -1): ArmPose => ({ sx: -1.5, sz: -s * 0.12, ex: -2.2, ez: 0, wx: 0.35, wy: s * 0.6, wz: 0, fingers: "relax" }),
  peace: (s: 1 | -1): ArmPose => ({ sx: -1.6, sz: s * 0.14, ex: -2.18, ez: 0, wx: 0.15, wy: s * 1.57, wz: 0, fingers: "peace" }),
};

/** Thumb, index, middle, ring, pinky. */
const FINGER_LEN = [0.024, 0.03, 0.034, 0.031, 0.025];
/** Knuckle positions across the palm: a slight arc, the middle finger furthest out. */
const KNUCKLES: [number, number][] = [[0.0205, -0.061], [0.007, -0.064], [-0.007, -0.063], [-0.0205, -0.059]];
const HAND_SCALE = 1.12;

function Hand({ side, skin, line, finger }: { side: 1 | -1; skin: THREE.Material; line: string; finger: (i: number) => (g: THREE.Group | null) => void }) {
  return (
    <group scale={HAND_SCALE}>
      {/* Palm: thin across the hand, facing the body when the arm hangs. */}
      <mesh position={[0, -0.036, 0]} scale={[0.4, 1, 0.98]} material={skin}>
        <sphereGeometry args={[0.032, 18, 14]} />
        <Outlines thickness={LINE * 0.7} color={line} />
      </mesh>
      {KNUCKLES.map(([z, y], i) => (
        <group key={i} position={[0, y, z]} ref={finger(i + 1)}>
          <mesh position={[0, -FINGER_LEN[i + 1] / 2, 0]} material={skin}>
            <capsuleGeometry args={[0.0058, FINGER_LEN[i + 1], 6, 10]} />
            <Outlines thickness={LINE * 0.6} color={line} />
          </mesh>
        </group>
      ))}
      <group position={[-side * 0.004, -0.028, 0.026]} rotation={[0.5, 0, 0]} ref={finger(0)}>
        <mesh position={[0, -FINGER_LEN[0] / 2, 0]} material={skin}>
          <capsuleGeometry args={[0.0068, FINGER_LEN[0], 6, 10]} />
          <Outlines thickness={LINE * 0.6} color={line} />
        </mesh>
      </group>
    </group>
  );
}

/** Upper arm from the shoulder joint (y = 0) to the elbow, and forearm from the elbow to the wrist. */
// Both end in a rounded cap of the same radius at the elbow, so the joint stays round when it bends.
// The top cap stays inside the deltoid sphere, so its outline does not draw a seam across the shoulder.
const UPPER_ARM: Profile = [[0, 0.026], [0.03, 0.02], [0.04, 0.004], [0.042, -0.04], [0.04, -0.12], [0.036, -0.22], [0.032, -0.29], [0.03, -0.33], [0.026, -0.345], [0.015, -0.356], [0, -0.36]];
const FOREARM: Profile = [[0, 0.03], [0.015, 0.026], [0.026, 0.015], [0.03, 0], [0.032, -0.03], [0.033, -0.07], [0.031, -0.12], [0.026, -0.2], [0.022, -0.25], [0.021, -0.272], [0, -0.284]];
const ELBOW = -0.33;

/**
 * Muscle shape on the round arm profiles (s = side; +x is outward when the arm
 * hangs, +z forward). Upper arm: biceps in front, triceps behind, fuller below
 * the shoulder outside, flatter against the body, narrowing above the elbow.
 */
const upperArmWarp = (s: 1 | -1) => (v: THREE.Vector3) => {
  const h = Math.hypot(v.x, v.z);
  if (h < 1e-6) return;
  const y = v.y;
  const out = toward((s * v.x) / h);
  const inn = toward((-s * v.x) / h);
  const d =
    toward(v.z / h) * 0.004 * bell(y, -0.17, 0.08) +
    toward(-v.z / h) * 0.004 * bell(y, -0.12, 0.08) +
    out * 0.003 * bell(y, -0.06, 0.06) -
    inn * 0.003 * bell(y, -0.15, 0.12) -
    (out + inn) * 0.002 * bell(y, -0.28, 0.035);
  v.x += (v.x / h) * d;
  v.z += (v.z / h) * d;
};
/** Forearm: muscle below the elbow (front and outside), elbow point behind, a flatter wrist (wide front to back, thin across). */
const forearmWarp = (s: 1 | -1) => (v: THREE.Vector3) => {
  const h = Math.hypot(v.x, v.z);
  if (h < 1e-6) return;
  const y = v.y;
  const d =
    (toward(v.z / h) + toward((s * v.x) / h)) * 0.0035 * bell(y, -0.065, 0.06) +
    toward(-v.z / h) * 0.003 * bell(y, 0.004, 0.022);
  v.x += (v.x / h) * d;
  v.z += (v.z / h) * d;
  const flat = THREE.MathUtils.smoothstep(-y, 0.13, 0.26);
  v.x *= 1 - 0.17 * flat;
  v.z *= 1 + 0.07 * flat;
};
const ARM_WARP = {
  upper: { 1: upperArmWarp(1), [-1]: upperArmWarp(-1) } as Record<1 | -1, (v: THREE.Vector3) => void>,
  fore: { 1: forearmWarp(1), [-1]: forearmWarp(-1) } as Record<1 | -1, (v: THREE.Vector3) => void>,
};
const WRIST = -0.272;
const SHOULDER_X = 0.232;

/** A sleeve over a limb profile: from the top down to `to`, `off` off the skin, open at the hem. */
function sleeveProfile(p: Profile, to: number, off: number): Profile {
  const top = Math.max(...p.map(([, y]) => y));
  return [[0, top + off], ...p.filter(([r, y]) => r > 0 && y >= to).map(([r, y]) => [r + off, y] as [number, number])];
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
  const upperGeo = useLathe(useMemo(() => smooth(UPPER_ARM), []), { sx: 1, sz: 1, warp: ARM_WARP.upper[side] });
  const foreGeo = useLathe(useMemo(() => smooth(FOREARM), []), { sx: 1, sz: 1, warp: ARM_WARP.fore[side] });
  const upperSleeveGeo = useLathe(useMemo(() => smooth(sleeveProfile(UPPER_ARM, -upperSleeve, 0.009)), [upperSleeve]), { sx: 1, sz: 1, warp: ARM_WARP.upper[side] });
  const foreSleeveGeo = useLathe(useMemo(() => smooth(sleeveProfile(FOREARM, -0.225, 0.009)), []), { sx: 1, sz: 1, warp: ARM_WARP.fore[side] });
  return (
    <group ref={shoulder} position={[side * SHOULDER_X, 1.185, 0]} rotation={[0.05, 0, side * 0.1]}>
      {/* Deltoid: rounds the shoulder into the torso (no outline, so there is no seam). */}
      <mesh position={[side * -0.006, -0.003, 0]} scale={[1, 1.06, 0.92]} material={sleeved ? sleeve : skin}>
        <sphereGeometry args={[sleeved ? 0.051 : 0.045, 32, 20]} />
      </mesh>
      <mesh geometry={upperGeo} material={skin}>
        <Outlines thickness={LINE} color={skinLine} />
      </mesh>
      {sleeved && (
        <mesh geometry={upperSleeveGeo} material={sleeve}>
          <Outlines thickness={LINE} color={clothLine} />
        </mesh>
      )}
      <group ref={elbow} position={[0, ELBOW, 0]}>
        {/* Fills the joint when the elbow bends. */}
        <mesh material={skin}>
          <sphereGeometry args={[0.03, 20, 14]} />
        </mesh>
        <mesh geometry={foreGeo} material={skin}>
          <Outlines thickness={LINE} color={skinLine} />
        </mesh>
        {forearmSleeve && (
          <mesh geometry={foreSleeveGeo} material={sleeve}>
            <Outlines thickness={LINE} color={clothLine} />
          </mesh>
        )}
        {cuff && (
          <mesh position={[0, 0.005, 0]}>
            <cylinderGeometry args={[0.045, 0.043, 0.05, 20]} />
            <meshBasicMaterial color={cuff} />
            <Outlines thickness={LINE} color={clothLine} />
          </mesh>
        )}
        <group ref={wrist} position={[0, WRIST, 0]}>
          <Hand side={side} skin={skin} line={skinLine} finger={finger} />
        </group>
      </group>
    </group>
  );
}

// ---- coat, suit, saree

/**
 * Open-front coat: over the torso like a heavy jacket, then flaring a little
 * over the hips down to just above the knee. Sized from the torso at the
 * hips, so it clears every figure, the trousers and the legs.
 */
function coatProfile(p: Profile): Profile {
  const hip = radiusAt(p, 0.5) + 0.03;
  const upper = p.filter(([r, y]) => r > 0 && y > 0.56 && y < 1.285).map(([r, y]) => [r + 0.03, y] as [number, number]);
  return smooth([[hip + 0.045, 0.02], [hip + 0.03, 0.2], [hip + 0.012, 0.38], [hip, 0.5], ...upper, [0.09, 1.29], [0, 1.29]]);
}

/** Saree skirt top: tied just below the navel. */
const SAREE_WAIST = 0.7;
const SAREE_HEM = -0.655;

/**
 * The wrapped saree skirt, from the waist to the ankles: close round the
 * hips, then falling nearly straight with a slight flare. Open at both ends.
 */
function sareeSkirtProfile(p: Profile): Profile {
  const hip = radiusAt(p, 0.5) + 0.012;
  const mid = p.filter(([r, y]) => r > 0 && y > 0.52 && y < SAREE_WAIST).map(([r, y]) => [r + 0.008, y] as [number, number]);
  return smooth([[hip + 0.03, SAREE_HEM], [hip + 0.02, -0.4], [hip + 0.008, 0], [hip + 0.002, 0.3], [hip, 0.45], ...mid, [radiusAt(p, SAREE_WAIST) + 0.006, SAREE_WAIST]]);
}

/**
 * Depth of the saree skirt (share of its width): at least as deep as the
 * body, and deeper than the torso below the hips, so it falls over the
 * front of the thighs and the seat instead of hugging them.
 */
const sareeDepth = (y: number, front: boolean) => Math.max(depthAt(y, front), front ? 0.78 : 0.86);
/** Applies sareeDepth to the skirt lathe (built with the torso depth). */
const SAREE_SKIRT_WARP = (v: THREE.Vector3) => {
  v.z *= sareeDepth(v.y, v.z >= 0) / depthAt(v.y, v.z >= 0);
};

/** A point on the saree skirt's front (x across, y height), off the cloth. */
function skirtPoint(skirt: Profile, x: number, y: number, off: number): V3 {
  const R = radiusAt(skirt, y) + off;
  const k = Math.min(0.98, Math.abs(x) / (TORSO_SX * R));
  return [x, squashY(y), sareeDepth(y, true) * R * Math.sqrt(1 - k * k)];
}

/** A loop round the saree skirt at height y (the hem border). */
function aroundSkirt(skirt: Profile, y: number, off: number, n = 64): V3[] {
  const R = radiusAt(skirt, y) + off;
  return Array.from({ length: n + 1 }, (_, i) => {
    const a = (i / n) * Math.PI * 2;
    const c = Math.cos(a);
    return [TORSO_SX * R * Math.sin(a), squashY(y), R * c * sareeDepth(y, c >= 0)] as V3;
  });
}

/** Front pleats of the saree: soft vertical folds, gathered at the waist and fuller lower down, on the skirt surface. */
function pleatGeometry(skirt: Profile) {
  const n = 64;
  const m = 56;
  const half = 0.065;
  const top = SAREE_WAIST - 0.03;
  const pos: number[] = [];
  const idx: number[] = [];
  for (let j = 0; j <= m; j++) {
    const y = top + (SAREE_HEM + 0.004 - top) * (j / m);
    const depth = 0.0055 * THREE.MathUtils.smoothstep(top - y, 0, 0.25);
    for (let i = 0; i <= n; i++) {
      const x = -half + (2 * half * i) / n;
      // Folds fade out at the panel's sides so it merges into the skirt.
      const fold = (0.5 + 0.5 * Math.cos((2 * Math.PI * x) / 0.021)) * (1 - THREE.MathUtils.smoothstep(Math.abs(x), half * 0.6, half));
      pos.push(...skirtPoint(skirt, x, y, 0.0025 + depth * fold));
    }
  }
  for (let j = 0; j < m; j++) {
    for (let i = 0; i < n; i++) {
      const a = j * (n + 1) + i;
      idx.push(a, a + n + 2, a + 1, a, a + n + 1, a + n + 2);
    }
  }
  const g = new THREE.BufferGeometry();
  g.setAttribute("position", new THREE.Float32BufferAttribute(pos, 3));
  g.setIndex(idx);
  return smoothNormals(g);
}

/**
 * The pallu: from the right of the waist, diagonally up across the chest,
 * over the left shoulder and down the back. Built as rows across the strip,
 * laid on the body (and the bust) just over the blouse. Returns the strip
 * and its two long edges, for the border.
 */
function palluGeometry(torso: Profile, bust: number, off = COVER.saree + 0.007, waist = SAREE_WAIST) {
  const across = 10;
  const rows: V3[][] = [];
  const row = (f: (u: number) => V3) => rows.push(Array.from({ length: across + 1 }, (_, j) => f((j / across) * 2 - 1)));
  // Diagonal across the front.
  const [ax, ay] = [-0.155, waist - 0.015];
  const [bx, by] = [0.122, 1.165];
  const len = Math.hypot(bx - ax, by - ay);
  const [nx, ny] = [-(by - ay) / len, (bx - ax) / len];
  for (let i = 0; i <= 32; i++) {
    const t = i / 32;
    const w = 0.038 + 0.04 * Math.sin(Math.PI * Math.min(1, t * 1.15));
    const cx = ax + (bx - ax) * t;
    const cy = ay + (by - ay) * t;
    row((u) => onTorso(torso, cx + nx * u * w, cy + ny * u * w, off, 1, bust));
  }
  // Up over the left shoulder and down the back, widening as it falls.
  const sx = 0.122;
  const peak = shoulderTop(torso, sx);
  // Across runs the same way as on the diagonal (u = 1 towards the neck), so the strip does not twist.
  for (const y of [1.2, peak - 0.03]) row((u) => onTorso(torso, sx - u * 0.034, y, off, 1, bust));
  row((u) => [sx - u * 0.034, squashY(peak) + off, 0]);
  const back = [peak - 0.03, 1.16, 1.06, 0.95, 0.84, 0.73, 0.62];
  back.forEach((y, k) => {
    const w = 0.034 + 0.04 * (k / (back.length - 1));
    row((u) => onTorso(torso, sx - 0.01 * (k / back.length) - u * w, y, off, -1));
  });
  const pos: number[] = [];
  const idx: number[] = [];
  rows.forEach((r) => r.forEach((p) => pos.push(...p)));
  for (let k = 0; k < rows.length - 1; k++) {
    for (let j = 0; j < across; j++) {
      const a = k * (across + 1) + j;
      const c = a + across + 1;
      // Wound so the normals face out (the outline shell needs that).
      idx.push(a, c, a + 1, a + 1, c, c + 1);
    }
  }
  const g = new THREE.BufferGeometry();
  g.setAttribute("position", new THREE.Float32BufferAttribute(pos, 3));
  g.setIndex(idx);
  return { geo: smoothNormals(g), edges: [rows.map((r) => r[0]), rows.map((r) => r[across])] as [V3[], V3[]] };
}

/** The saree's draped parts: skirt, front pleats, pallu, and gold borders on the pallu and hem. */
function Saree({ torso, bust, cloth, line, ramp }: { torso: Profile; bust: number; cloth: THREE.Material; line: string; ramp: THREE.Texture }) {
  const skirtP = useMemo(() => sareeSkirtProfile(torso), [torso]);
  const skirt = useLathe(skirtP, { warp: SAREE_SKIRT_WARP });
  const pleats = useMemo(() => pleatGeometry(skirtP), [skirtP]);
  const pallu = useMemo(() => palluGeometry(torso, bust), [torso, bust]);
  const hem = useMemo(() => aroundSkirt(skirtP, SAREE_HEM + 0.008, 0.002), [skirtP]);
  const gold = useMemo(() => new THREE.MeshToonMaterial({ color: "#d4b06a", gradientMap: ramp }), [ramp]);
  return (
    <group>
      <mesh geometry={skirt} material={cloth}>
        <Outlines thickness={LINE} color={line} />
      </mesh>
      <mesh geometry={pleats} material={cloth} />
      <mesh geometry={pallu.geo} material={cloth}>
        <Outlines thickness={LINE} color={line} polygonOffset polygonOffsetFactor={4} />
      </mesh>
      <Polyline points={pallu.edges[0]} radius={0.003} material={gold} />
      <Polyline points={pallu.edges[1]} radius={0.003} material={gold} />
      <Polyline points={hem} radius={0.004} material={gold} />
    </group>
  );
}

/**
 * A towel tucked under the arms, to mid-thigh, or a bedsheet wrapped round
 * her to the ankles with a fold drawn up over one shoulder (as the pallu).
 */
function Wrap({ torso, bust, kind, cloth, line, ramp }: { torso: Profile; bust: number; kind: "towel" | "sheet"; cloth: THREE.Material; line: string; ramp: THREE.Texture }) {
  const towel = kind === "towel";
  const hemY = towel ? TOWEL_HEM : SHEET_HEM;
  const prof = useMemo(() => wrapProfile(torso, hemY, towel ? 0.02 : 0.05), [torso, hemY, towel]);
  const geo = useLathe(prof, { bust, warp: SAREE_SKIRT_WARP });
  const fold = useMemo(() => (towel ? null : palluGeometry(torso, bust, 0.03, 0.62)), [torso, bust, towel]);
  // The towel's rolled top edge and its tucked corner; a woven stripe near its hem.
  const roll = useMemo(() => aroundSkirt(prof, WRAP_TOP - 0.006, 0.002), [prof]);
  const hem = useMemo(() => aroundSkirt(prof, hemY + 0.03, 0.002), [prof, hemY]);
  const stripe = useMemo(() => new THREE.MeshToonMaterial({ color: towel ? "#c9d3dc" : "#cfc8e0", gradientMap: ramp }), [towel, ramp]);
  // The towel's loose end, down the front at one side, tucked in at the top.
  const edge = useMemo(
    () => Array.from({ length: 24 }, (_, k) => skirtPoint(prof, -0.075 - 0.012 * (k / 23), WRAP_TOP - 0.012 + (hemY + 0.004 - WRAP_TOP + 0.012) * (k / 23), 0.002)),
    [prof, hemY],
  );
  const tuck = useMemo(() => skirtPoint(prof, -0.07, WRAP_TOP - 0.03, 0.003), [prof]);
  return (
    <group>
      <mesh geometry={geo} material={cloth}>
        <Outlines thickness={LINE} color={line} />
      </mesh>
      <Polyline points={roll} radius={towel ? 0.008 : 0.006} material={cloth} />
      {towel && (
        <>
          <Polyline points={hem} radius={0.004} material={stripe} />
          <Polyline points={edge} radius={0.0035} material={cloth} />
          <mesh position={tuck} rotation={[-0.1, -0.35, 0.5]} material={cloth}>
            <boxGeometry args={[0.03, 0.03, 0.01]} />
            <Outlines thickness={LINE} color={line} />
          </mesh>
        </>
      )}
      {fold && (
        <mesh geometry={fold.geo} material={cloth}>
          <Outlines thickness={LINE} color={line} polygonOffset polygonOffsetFactor={4} />
        </mesh>
      )}
    </group>
  );
}

function OutfitMesh({ appearance, torso, bustR, cloth, ramp }: { appearance: Appearance; torso: Profile; bustR: number; cloth: THREE.Material; ramp: THREE.Texture }) {
  const outfit = appearance.outfit;
  const top = useMemo(() => topProfile(outfit, torso), [outfit, torso]);
  // Every torso layer carries the same bust, so fabric follows it exactly.
  // Bra (lingerie sets): the bust takes a push-up shape, on the skin and every layer over it.
  const push = pushFor(outfit);
  const inner = useLathe(top ?? [[0, 1], [0, 1.01]], { bust: bustR, push });
  // The open layer: the shirt over the tee, or the coat over its roll-neck.
  const isCoat = outfit === "coat";
  const openP = useMemo(() => (isCoat ? coatProfile(torso) : garment(torso, 0.026, 1.285, 0.086)), [isCoat, torso]);
  const shirt = useLathe(openP, { open: isCoat ? 0.3 : 0.34, bust: bustR });
  // The band runs round the ribcage under the cups; its top edge follows the lower curve of the bust.
  const underBust = bustR ? underBustY(bustR, push) : 0.99;
  const bikiniBand = useLathe(useMemo(() => band(torso, underBust - 0.024, underBust + 0.002, 0.005), [torso, underBust]), { bust: bustR, push });
  const laceMat = useMemo(() => new THREE.MeshBasicMaterial({ color: shade(appearance.outfit_color, 0.18) }), [appearance.outfit_color]);
  const clothLine = shade(appearance.outfit_color, -0.42);
  const accent = shade(appearance.outfit_color, -0.12);
  const isShirt = outfit === "open_shirt";
  const tee = useMemo(() => new THREE.MeshToonMaterial({ color: "#f5f2ee", gradientMap: ramp }), [ramp]);
  // Roll-neck under the coat: dark under a light coat, cream under a dark one.
  const light = new THREE.Color(appearance.outfit_color).getHSL({ h: 0, s: 0, l: 0 }).l > 0.55;
  const knit = useMemo(() => new THREE.MeshToonMaterial({ color: light ? "#33313a" : "#efe9df", gradientMap: ramp }), [light, ramp]);
  const button = useMemo(() => new THREE.MeshToonMaterial({ color: shade(appearance.outfit_color, -0.3), gradientMap: ramp }), [appearance.outfit_color, ramp]);
  const strapped = ["tank", "dress", "nightdress", "bralette", "babydoll", "bodysuit"].includes(outfit);
  const thin = outfit === "nightdress" || outfit === "babydoll" || outfit === "bralette";
  const strapTop = outfit === "tank" ? 1.12 : outfit === "dress" ? 1.125 : outfit === "bodysuit" ? 1.11 : outfit === "nightdress" ? 1.1 : LINGERIE_TOP;
  return (
    <group>
      {top && (
        <mesh geometry={inner} material={isShirt ? tee : isCoat ? knit : cloth}>
          <Outlines thickness={LINE} color={isShirt ? "#8c8580" : isCoat ? shade(light ? "#33313a" : "#efe9df", -0.4) : clothLine} />
        </mesh>
      )}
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
          {!appearance.bust && (
            <mesh position={[0.085, 1.09, 0.13]} rotation={[0, 0.55, 0]} material={cloth}>
              <boxGeometry args={[0.052, 0.058, 0.006]} />
              <Outlines thickness={LINE} color={clothLine} />
            </mesh>
          )}
        </group>
      )}
      {strapped && (
        <Straps torso={torso} bust={bustR} push={push} x={thin ? 0.08 : 0.09} top={strapTop} off={COVER[outfit]} radius={thin ? 0.0035 : outfit === "bodysuit" ? 0.006 : 0.008} material={cloth} />
      )}
      {outfit === "nightdress" && (
        // Lace trim along the neckline, over the bust.
        <Polyline points={aroundTorso(torso, 1.096, COVER.nightdress + 0.003, bustR)} radius={0.0055} material={laceMat} />
      )}
      {outfit === "bikini" && (
        <group>
          <mesh geometry={bikiniBand} material={cloth}>
            <Outlines thickness={LINE} color={clothLine} />
          </mesh>
          <Cups torso={torso} r={bustR} push={push} material={cloth} line={clothLine} />
          {/* Thin straps straight up from each cup, over the shoulder and down the back to the band. */}
          {([-1, 1] as const).map((s) => {
            const start = cupStrapPoint(torso, bustR, s, push, 0.006);
            const sx = s * 0.1;
            const peak = shoulderTop(torso, sx);
            // Sampled densely so the straight segments follow the curve of the chest and back, not dip under it.
            const up = Array.from({ length: 7 }, (_, k) => {
              const t = (k + 1) / 8;
              const y = start[1] + (peak - 0.012 - start[1]) * t;
              return onTorso(torso, sx + s * 0.012 * (1 - t), y, 0.0058, 1, bustR, push);
            });
            const down = Array.from({ length: 7 }, (_, k) => {
              const t = k / 6;
              return onTorso(torso, sx + s * 0.02 * t, peak - 0.012 + (underBust - 0.006 - peak + 0.012) * t, 0.0058, -1);
            });
            const points: V3[] = [start, ...up, [sx, squashY(peak) + 0.0058, 0], ...down];
            return <Polyline key={s} points={points} radius={0.0032} material={cloth} />;
          })}
        </group>
      )}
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
            <mesh key={s} position={onTorso(torso, s * 0.028, 1.17, COVER.hoodie + 0.004, 1, bustR)} rotation={[0.1, 0, 0]}>
              <cylinderGeometry args={[0.003, 0.003, 0.14, 6]} />
              <meshBasicMaterial color="#f4efe9" />
            </mesh>
          ))}
        </group>
      )}
      {isCoat && (
        <group>
          <mesh geometry={shirt} material={cloth}>
            {/* Offset back, so the shell does not fight the coat's inside where it hangs open. */}
            <Outlines thickness={LINE} color={clothLine} polygonOffset polygonOffsetFactor={4} />
          </mesh>
          {/* Wide lapels down the opening, and a turned-up collar at the back of the neck. */}
          {([-1, 1] as const).map((s) => (
            <mesh key={s} position={onTorso(torso, s * 0.085, 1.17, 0.036, 1, bustR)} rotation={[-0.2, s * 0.35, -s * 0.32]} material={cloth}>
              <boxGeometry args={[0.04, 0.15, 0.008]} />
              <Outlines thickness={LINE} color={clothLine} />
            </mesh>
          ))}
          <mesh position={[0, 1.3, -0.012]} rotation={[Math.PI / 2 + 0.15, 0, 0]} scale={[1.15, 0.95, 1]} material={cloth}>
            <torusGeometry args={[0.083, 0.016, 12, 40, Math.PI * 1.25]} />
            <Outlines thickness={LINE} color={clothLine} />
          </mesh>
        </group>
      )}
      {(outfit === "bralette" || outfit === "babydoll") && (
        // Scalloped lace along the neckline, and under the bust on the babydoll (where its skirt starts).
        <group>
          <Polyline points={aroundTorso(torso, LINGERIE_TOP - 0.004, COVER[outfit] + 0.003, bustR, 64, push)} radius={0.005} material={laceMat} />
          {outfit === "babydoll" && <Polyline points={aroundTorso(torso, underBust - 0.006, 0.012, bustR, 64, push)} radius={0.0045} material={laceMat} />}
          {outfit === "bralette" && <Polyline points={aroundTorso(torso, 0.905, 0.008, 0, 64)} radius={0.006} material={laceMat} />}
        </group>
      )}
      {(outfit === "towel" || outfit === "sheet") && <Wrap torso={torso} bust={bustR} kind={outfit} cloth={cloth} line={clothLine} ramp={ramp} />}
      {outfit === "saree" && <Saree torso={torso} bust={bustR} cloth={cloth} line={clothLine} ramp={ramp} />}
      {outfit === "suit" && (
        // Two buttons on the closed jacket.
        <group>
          {[0.96, 0.88].map((y) => (
            <mesh key={y} position={onTorso(torso, 0.012, y, COVER.suit + 0.003, 1, bustR)} material={button}>
              <sphereGeometry args={[0.0065, 12, 10]} />
            </mesh>
          ))}
        </group>
      )}
      {(outfit === "blazer" || outfit === "suit") && (
        <group>
          {/* Blouse V and lapels, on the upper chest above the bust. */}
          <mesh position={onTorso(torso, 0, 1.235, COVER.blazer + 0.002)} rotation={[-0.25, 0, -Math.PI / 2]}>
            <circleGeometry args={[0.05, 3]} />
            <meshToonMaterial color="#f6f2ec" gradientMap={ramp} />
          </mesh>
          {([-1, 1] as const).map((s) => (
            <mesh key={s} position={onTorso(torso, s * 0.03, 1.228, COVER.blazer + 0.004)} rotation={[-0.25, s * 0.25, -s * 0.52]}>
              <boxGeometry args={[0.018, 0.1, 0.006]} />
              <meshBasicMaterial color={shade(appearance.outfit_color, 0.08)} />
            </mesh>
          ))}
        </group>
      )}
    </group>
  );
}

/** A fine gold chain lying on the skin round the base of the neck, with a small pendant. */
function Necklace({ torso }: { torso: Profile }) {
  const gold = useMemo(() => new THREE.MeshStandardMaterial({ color: "#e3c27a", metalness: 0.85, roughness: 0.22 }), []);
  const points = useMemo(() => {
    const front: V3[] = [];
    for (let i = 0; i <= 16; i++) {
      const t = (i / 16) * 2 - 1;
      front.push(onTorso(torso, t * 0.085, 1.31 - 0.055 * (1 - t * t), 0.004));
    }
    // Up the sides to the back of the neck.
    return [[-0.058, 1.335, -0.022] as V3, ...front, [0.058, 1.335, -0.022] as V3];
  }, [torso]);
  const tip = points[9];
  return (
    <group>
      <Polyline points={points} radius={0.0022} material={gold} />
      <mesh position={[tip[0], tip[1] - 0.008, tip[2] + 0.004]} material={gold}>
        <sphereGeometry args={[0.0065, 12, 12]} />
      </mesh>
    </group>
  );
}

// ------------------------------------------------------------- avatar

export type Gesture = "none" | "wave" | "cheek" | "peace" | "wink" | "smile";
/** How she reacts to a message she sends (lib/emote.ts picks it). */
export type Emote = "happy" | "shy" | "angry" | "sad" | "surprised";
export type Reaction = "idle" | "thinking" | Emote;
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

  // Skin: the same three bands, with soft edges so curved limbs shade smoothly.
  const skinRamp = useToonRamp([110, 190, 255], 0.05);
  const skinMat = useMemo(() => new THREE.MeshToonMaterial({ color: appearance.skin_tone, gradientMap: skinRamp }), [appearance.skin_tone, skinRamp]);
  // Faces stay mostly flat-lit, as in illustration.
  const faceMat = useMemo(() => new THREE.MeshToonMaterial({ color: appearance.skin_tone, gradientMap: faceRamp }), [appearance.skin_tone, faceRamp]);
  // The bikini (bra and briefs) shades with soft band edges, like the briefs: no hard band across the moulded cups.
  const clothRamp = LINGERIE.includes(appearance.outfit) ? skinRamp : ramp;
  const clothMat = useMemo(
    () => new THREE.MeshToonMaterial({ color: appearance.outfit_color, gradientMap: clothRamp, side: THREE.DoubleSide }),
    [appearance.outfit_color, clothRamp],
  );
  const headGeo = useHeadGeometry(appearance.face);
  const full = !!appearance.full_body;
  const figure = appearance.figure ?? "";
  const torsoP = useMemo(() => torsoProfile(figure, full), [figure, full]);
  // The bikini needs a bust to sit on, even with the default build.
  const bustR = BUST[appearance.bust ?? ""] || (LINGERIE.includes(appearance.outfit) ? 0.042 : 0);
  // Full body: the pelvis blends smoothly over the tops of the thighs (one skin surface, no seam).
  const hipWarp = useMemo(() => (full ? blendHips(legProfile(figure)) : undefined), [full, figure]);
  const torso = useLathe(torsoP, { bust: bustR, push: pushFor(appearance.outfit), warp: hipWarp });
  const skinLine = shade(appearance.skin_tone, -0.38);
  const clothLine = shade(appearance.outfit_color, -0.42);
  const brow = mix(shade(appearance.hair_color, 0.1), "#3b2620", 0.35);
  const outfit = appearance.outfit;
  const bare = isBare(appearance);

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
      // An emote holds her face: no idle gesture over it.
      if (reaction !== "idle" && reaction !== "thinking") active.current = null;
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
    // Emotes also turn her head (applied below with lookAside).
    let emoteAside = 0;
    switch (reaction) {
      case "shy":
        // Eyes down, full blush, hand to her cheek, head dipped and turned away.
        e.eyeL = e.eyeR = "shy";
        e.mouth = "wavy";
        e.blush = 1;
        left = POSES.cheek(-1);
        tilt = -0.14;
        nod = 0.12;
        emoteAside = 0.22;
        break;
      case "angry":
        // "Hmph": brows down, a pout, chin up and looking away.
        e.eyeL = e.eyeR = "angry";
        e.mouth = "pout";
        e.blush = 0.55;
        nod = -0.06;
        emoteAside = 0.3;
        break;
      case "sad":
        e.eyeL = e.eyeR = "sad";
        e.mouth = "frown";
        e.blush = 0.4;
        tilt = 0.1;
        nod = 0.14;
        break;
      case "surprised":
        e.eyeL = e.eyeR = "wide";
        e.mouth = "o";
        e.blush = 0.8;
        nod = -0.08;
        break;
    }
    switch (g) {
      case "wave":
        left = POSES.wave(-1); // the hand on her left stays in frame with the 3/4 turn, clear of her hair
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
    let lookAside = emoteAside;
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
        // Any open eye blinks, the emote eyes too; smiling eyes are already shut.
        if (e.eyeL !== "happy") e.eyeL = "closed";
        if (e.eyeR !== "happy") e.eyeR = "closed";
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
        <Navel torso={torsoP} skin={appearance.skin_tone} ramp={skinRamp} />
        {appearance.outfit === "bikini" && bustR > 0 && <Cleavage torso={torsoP} r={bustR} push={1} skin={appearance.skin_tone} ramp={skinRamp} />}
        {appearance.outfit === "bikini" && bare && bustR > 0 && (
          <SkinDetails
            torso={torsoP}
            r={bustR}
            skin={appearance.skin_tone}
          />
        )}
        {appearance.outfit === "bikini" && (
  <PubicShade
    torso={torsoP}
    skin={appearance.skin_tone}
  />
)}
        {!bare && <OutfitMesh appearance={appearance} torso={torsoP} bustR={bustR} cloth={clothMat} ramp={ramp} />}
        {full && <Legs figure={figure} torso={torsoP} outfit={outfit} outfitColor={appearance.outfit_color} bare={bare} skin={skinMat} skinLine={skinLine} ramp={ramp} />}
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
          <cylinderGeometry args={[0.043, 0.053, 0.22, 24]} />
          <Outlines thickness={LINE} color={skinLine} />
        </mesh>
        {appearance.style === "elegant" && <Necklace torso={torsoP} />}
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


// /Users/subhammahanty/crazy-material-dont-touch/orcha-companion/frontend/components/avatar/avatar-model.tsx
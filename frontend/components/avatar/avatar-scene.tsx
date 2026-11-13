"use client";

import { Canvas, useThree } from "@react-three/fiber";
import { ContactShadows, OrbitControls, useGLTF } from "@react-three/drei";
import { Component, Suspense, useEffect, type ReactNode } from "react";
import type { Appearance } from "@/types";
import { AvatarModel, GROUND, type Gesture, type Mood, type Reaction } from "./avatar-model";

export type Framing = "portrait" | "bust" | "wide" | "full";

const FRAMING: Record<Framing, { position: [number, number, number]; target: [number, number, number]; fov: number }> = {
  portrait: { position: [0, 1.56, 1.25], target: [0, 1.53, 0], fov: 30 },
  bust: { position: [0, 1.42, 1.8], target: [0, 1.39, 0], fov: 30 },
  wide: { position: [0, 1.15, 2.9], target: [0, 1.1, 0], fov: 30 },
  // Head to toe (appearance.full_body).
  // Head (1.76) to floor (GROUND, about -0.57).
  full: { position: [0, 0.62, 4.75], target: [0, 0.6, 0], fov: 30 },
};

/** Moves the camera when the framing changes (the Canvas camera prop only applies once). */
function CameraRig({ position, target }: { position: [number, number, number]; target: [number, number, number] }) {
  const camera = useThree((s) => s.camera);
  useEffect(() => {
    camera.position.set(...position);
    camera.lookAt(...target);
  }, [camera, position, target]);
  return null;
}

/** Loads a real character asset when appearance.model_url is set. */
function GLBModel({ url }: { url: string }) {
  const gltf = useGLTF(url);
  return <primitive object={gltf.scene} />;
}

/** Falls back to the procedural avatar if a GLB fails to load. */
class ModelBoundary extends Component<{ fallback: ReactNode; children: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

export default function AvatarScene({
  appearance,
  framing = "bust",
  interactive = false,
  animate = true,
  gesture,
  reaction,
  greet,
  mood,
}: {
  appearance: Appearance;
  framing?: Framing;
  interactive?: boolean;
  animate?: boolean;
  gesture?: Gesture;
  reaction?: Reaction;
  greet?: boolean;
  mood?: Mood;
}) {
  const f = FRAMING[appearance.full_body ? "full" : framing];
  const procedural = (
    <AvatarModel appearance={appearance} animate={animate} followPointer={!interactive} gesture={gesture} reaction={reaction} greet={greet} mood={mood} />
  );
  return (
    <Canvas
      dpr={[1, 2]}
      // Illustration look: no filmic tone mapping, colours render as chosen.
      flat
      camera={{ position: f.position, fov: f.fov, near: 0.1, far: 20 }}
      gl={{ antialias: true, alpha: true, powerPreference: "high-performance" }}
      onCreated={({ camera }) => camera.lookAt(...f.target)}
      fallback={
        <div className="grid h-full place-items-center p-6 text-center text-sm text-muted-foreground">
          3D preview needs WebGL, which this browser doesn&apos;t support.
        </div>
      }
      aria-label="3D preview of your companion"
    >
      <CameraRig position={f.position} target={f.target} />
      {/* Cel shading: toon materials pick up every light, even from behind, so keep
          it to neutral ambient + key + fill; the glow comes from the CSS backdrop. */}
      <ambientLight intensity={0.78} />
      <directionalLight position={[1.2, 2.4, 3]} intensity={1.4} color="#fff4ee" />
      <directionalLight position={[-2, 1.4, 1.5]} intensity={0.3} color="#ffffff" />
      <Suspense fallback={null}>
        {appearance.model_url ? (
          <ModelBoundary fallback={procedural}>
            <GLBModel url={appearance.model_url} />
          </ModelBoundary>
        ) : (
          procedural
        )}
      </Suspense>
      <ContactShadows position={[0, appearance.full_body ? GROUND : 0.5, 0]} opacity={0.35} scale={2.4} blur={2.4} far={1.2} />
      {interactive && (
        <OrbitControls
          target={f.target}
          enablePan={false}
          enableZoom={false}
          minPolarAngle={Math.PI / 2 - 0.35}
          maxPolarAngle={Math.PI / 2 + 0.2}
          minAzimuthAngle={-Math.PI / 2.2}
          maxAzimuthAngle={Math.PI / 2.2}
          enableDamping
        />
      )}
    </Canvas>
  );
}

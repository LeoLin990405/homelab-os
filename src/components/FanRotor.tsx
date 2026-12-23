import { useEffect, useId, useRef, type ReactNode } from "react";

type Spin = { angle: number; rpm: number; target: number; start: number; duration: number };

// Integrate smoothstep analytically so dropped frames and RPM changes never reset the angle.
export function sampleSpin(spin: Spin, now: number) {
  const elapsed = Math.max(0, now - spin.start);
  const t = Math.min(1, elapsed / spin.duration);
  const delta = spin.target - spin.rpm;
  const integral = spin.duration * (spin.rpm * t + delta * t ** 3 * (1 - t / 2));
  const steady = Math.max(0, elapsed - spin.duration) * spin.target;
  return {
    angle: (spin.angle + (integral + steady) * 360 / 60000) % 360,
    rpm: spin.rpm + delta * t * t * (3 - 2 * t),
  };
}

export function changeSpin(spin: Spin | undefined, target: number, now: number): Spin {
  const current = spin ? sampleSpin(spin, now) : { angle: 0, rpm: 0 };
  const duration = target === 0 ? 1150 : current.rpm === 0 ? 750 : 420;
  return { ...current, start: now, target, duration };
}

export function FanRotor({ rpm, radius, children }: { rpm?: number; radius: number; children: ReactNode }) {
  const blades = useRef<SVGGElement>(null);
  const blur = useRef<SVGCircleElement>(null);
  const motion = useRef<Spin | undefined>(undefined);
  const id = useId();
  const target = rpm != null && Number.isFinite(rpm) && rpm >= 0 ? rpm : undefined;

  useEffect(() => {
    const rotor = blades.current!;
    const disk = blur.current!;
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
    let frame = 0;
    let previous = performance.now();
    let interval = 1000 / 60;
    function draw(now: number) {
      const spin = motion.current!;
      const sample = sampleSpin(spin, now);
      if (now > previous) interval += (Math.min(50, now - previous) - interval) * 0.15;
      previous = now;
      // Seven blades repeat every 1/7 turn. Blend into the swept disk before aliasing.
      const pitch = sample.rpm * interval * 7 / 60000;
      const mix = Math.min(1, Math.max(0, (pitch - 0.15) / 0.35));
      rotor.setAttribute("transform", `rotate(${sample.angle.toFixed(2)})`);
      rotor.style.opacity = String(1 - 0.90 * mix);
      disk.style.opacity = String(mix * Math.min(1, 0.72 + sample.rpm / 10000));
      if (sample.rpm > 0 || spin.target > 0) frame = requestAnimationFrame(draw);
    }
    function sync() {
      cancelAnimationFrame(frame);
      const now = performance.now();
      if (target === undefined || reduced.matches || document.hidden) {
        const angle = motion.current ? sampleSpin(motion.current, now).angle : 0;
        motion.current = { angle, target: 0, start: now, duration: 1, rpm: 0 };
        rotor.style.opacity = "1";
        disk.style.opacity = "0";
        return;
      }
      previous = now;
      motion.current = changeSpin(motion.current, target, now);
      draw(now);
    }
    sync();
    reduced.addEventListener("change", sync);
    document.addEventListener("visibilitychange", sync);
    return () => {
      cancelAnimationFrame(frame);
      reduced.removeEventListener("change", sync);
      document.removeEventListener("visibilitychange", sync);
    };
  }, [target]);

  return (
    <g data-fan-rpm={target}>
      <defs>
        <radialGradient id={id}>
          <stop offset=".2" stopColor="#10151c" />
          <stop offset=".55" stopColor="#202932" />
          <stop offset=".9" stopColor="#354453" />
          <stop offset=".98" stopColor="#283640" />
          <stop offset="1" stopColor="#10151c" />
        </radialGradient>
      </defs>
      <circle ref={blur} r={radius} fill={`url(#${id})`} opacity="0" />
      <g ref={blades}>{children}</g>
    </g>
  );
}

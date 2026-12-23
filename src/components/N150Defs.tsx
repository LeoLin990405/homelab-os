import { memo } from "react";

const repeat = (n: number, draw: (i: number) => string) => Array.from({ length: n }, (_, i) => draw(i));

const finishes = {
  body: ["#48494b", "#26272a", "#353639", "#242529", "#18191c"],
  face: ["#292a2c", "#393a3c", "#2d2e31", "#232427", "#1c1d20"],
  rail: ["#08090b", "#414348", "#303135", "#252629", "#111215", "#48494c", "#101114"],
  top: ["#54565a", "#383a3e", "#292a2e", "#353639", "#242529"],
  fin: ["#0b0c0d", "#656769", "#393b3f", "#2a2c2e", "#151618", "#070809"],
  jack: ["#777d82", "#e2e3e3", "#fafafa", "#93989b", "#dadcdd", "#686b71"],
  gold: ["#604221", "#efc66a", "#fff1b5", "#af7736", "#45331b"],
  cavity: ["#020305", "#121417", "#040506", "#282b30"],
  blade: ["#0c0d0f", "#272c30", "#171b1f", "#070809"],
};

const StaticDefs = memo(function StaticDefs() {
  return (
    <defs>
      {Object.entries(finishes).map(([id, colors]) => (
        <linearGradient
          key={id}
          id={"bk-" + id}
          x2={id === "cavity" ? "0" : "1"}
          y2={["fin", "rail"].includes(id) ? "0" : "1"}
        >
          {colors.map((color, i) => (
            <stop key={i} offset={i / (colors.length - 1)} stopColor={color} />
          ))}
        </linearGradient>
      ))}
      <radialGradient id="bk-head" cx=".32" cy=".23" r=".85">
        <stop stopColor="#87898b" />
        <stop offset=".31" stopColor="#414245" />
        <stop offset=".75" stopColor="#1a1b1c" />
        <stop offset="1" stopColor="#070708" />
      </radialGradient>
      <radialGradient id="bk-fan-glow" cx=".5" cy=".5" r=".5">
        <stop offset=".68" stopColor="#4fe1ff" stopOpacity="0" />
        <stop offset=".84" stopColor="#4fe1ff" stopOpacity=".58" />
        <stop offset=".95" stopColor="#4fe1ff" stopOpacity=".24" />
        <stop offset="1" stopColor="#4fe1ff" stopOpacity="0" />
      </radialGradient>
      <pattern id="bk-grain" patternUnits="userSpaceOnUse" width="37" height="31">
        <path
          d={repeat(146, (i) => `M${(i * 73.4) % 37} ${(i * i * 0.92) % 31}h.7`).join("")}
          stroke="white"
          strokeOpacity=".09"
        />
        <path
          d={repeat(120, (i) => `M${(i * 17.7) % 37} ${(i * i * 1.23) % 31}h1`).join("")}
          stroke="black"
          strokeOpacity=".15"
        />
      </pattern>
      <g id="bk-screw">
        <circle r="14.5" fill="#101113" stroke="#65666a" strokeWidth=".8" />
        <circle r="12.3" fill="url(#bk-head)" stroke="#060708" strokeWidth="1.3" />
        <path d="M-7 -2H-2V-7H2V-2H7V2H2V7H-2V2H-7Z" fill="#090a0b" stroke="#77797b" strokeWidth=".8" />
        <path d="M-6 2H-2V6M2 2H6" stroke="#92959b" fill="none" />
      </g>
      <g id="bk-plug">
        <circle r="18" fill="url(#bk-face)" stroke="#0c0d0f" />
        <path d="M-18 0A18 18 0 0 0 18 0" stroke="#696b6d" fill="none" />
      </g>
      <g id="bk-wifi" stroke="#ececee" strokeWidth="2.3" strokeLinecap="round" fill="none">
        <path d="M-12 0Q0 -11 12 0M-8 4Q0 -4 8 4M-4 8Q0 4 4 8M0 11v1" />
      </g>
    </defs>
  );
});

// Shared SVG gradients, grain pattern and fastener symbols for the N150Chassis model.
export const N150Defs = memo(function N150Defs() {
  return (
    <svg className="pointer-events-none absolute" aria-hidden="true" width="0" height="0">
      <StaticDefs />
    </svg>
  );
});

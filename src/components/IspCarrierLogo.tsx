// Carrier SVG brand badges

export type IspCarrierId = "telecom" | "unicom" | "mobile" | "other";

export function IspCarrierLogo({
  carrierId = "other",
  size = 18,
}: {
  carrierId?: IspCarrierId | string;
  size?: number;
}) {
  if (carrierId === "telecom") {
    return (
      <img
        alt=""
        width={size}
        height={size}
        src="/china-telecom.svg"
        className="shrink-0"
      />
    );
  }

  if (carrierId === "unicom") {
    // China Unicom inspired vermilion Chinese-knot geometric emblem
    return (
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="none"
        aria-hidden="true"
        className="shrink-0"
      >
        <rect x="1" y="1" width="22" height="22" rx="6" fill="#E60012" fillOpacity="0.12" />
        <path
          d="M12 5.2L15.4 8.6L12 12L8.6 8.6L12 5.2ZM12 12L15.4 15.4L12 18.8L8.6 15.4L12 12Z"
          stroke="#E60012"
          strokeWidth="1.9"
          strokeLinejoin="round"
        />
        <path
          d="M6.2 12L9.1 9.1M17.8 12L14.9 9.1M6.2 12L9.1 14.9M17.8 12L14.9 14.9"
          stroke="#E60012"
          strokeWidth="1.9"
          strokeLinecap="round"
        />
      </svg>
    );
  }

  if (carrierId === "mobile") {
    // China Mobile inspired blue-and-green dual wave emblem
    return (
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="none"
        aria-hidden="true"
        className="shrink-0"
      >
        <rect x="1" y="1" width="22" height="22" rx="6" fill="#0085D0" fillOpacity="0.12" />
        <path
          d="M5.5 11.2C7.4 8.2 10.6 7.4 13.6 9.3C15.5 10.5 17.1 10.7 18.6 9.6"
          stroke="#0085D0"
          strokeWidth="2.3"
          strokeLinecap="round"
        />
        <path
          d="M5.5 14.6C7.6 13.3 9.7 13.5 11.7 14.8C14.2 16.4 16.8 15.8 18.6 13.2"
          stroke="#8DC63F"
          strokeWidth="2.3"
          strokeLinecap="round"
        />
      </svg>
    );
  }

  // Generic clean ISP globe icon for any other / unknown carrier
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      aria-hidden="true"
      className="shrink-0"
    >
      <rect x="1" y="1" width="22" height="22" rx="6" fill="currentColor" fillOpacity="0.08" />
      <circle cx="12" cy="12" r="6.5" stroke="currentColor" strokeOpacity="0.7" strokeWidth="1.6" />
      <ellipse cx="12" cy="12" rx="3" ry="6.5" stroke="currentColor" strokeOpacity="0.7" strokeWidth="1.4" />
      <path d="M5.8 12H18.2" stroke="currentColor" strokeOpacity="0.7" strokeWidth="1.4" />
    </svg>
  );
}

export function formatCarrierLabel(carrierId?: string, ispDisplay?: string): string {
  if (ispDisplay && ispDisplay.trim()) return ispDisplay.trim();
  if (carrierId === "telecom") return "China Telecom";
  if (carrierId === "unicom") return "China Unicom";
  if (carrierId === "mobile") return "China Mobile";
  return "WAN Internet";
}

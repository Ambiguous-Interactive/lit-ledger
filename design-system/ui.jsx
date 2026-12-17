// ui.jsx — shared primitives. All theme-driven via CSS vars (radii, fonts,
// colors swap with the active theme).

const Icon = ({ name, size = 18, strokeWidth = 1.6, style }) => {
  const p = {
    book: (
      <>
        <path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20" />
        <path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z" />
      </>
    ),
    "book-open": (
      <>
        <path d="M2 4h7a3 3 0 0 1 3 3v14a2 2 0 0 0-2-2H2z" />
        <path d="M22 4h-7a3 3 0 0 0-3 3v14a2 2 0 0 1 2-2h8z" />
      </>
    ),
    library: (
      <>
        <path d="M3 2v20" />
        <path d="M7 2v20" />
        <path d="M11 2v20" />
        <path d="M15 4l4 16" />
        <path d="M17 3l4 17" />
      </>
    ),
    "book-marked": (
      <>
        <path d="M10 2v8l3-2 3 2V2" />
        <path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20" />
        <path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z" />
      </>
    ),
    search: (
      <>
        <circle cx="11" cy="11" r="7" />
        <path d="m21 21-4.3-4.3" />
      </>
    ),
    plus: (
      <>
        <path d="M12 5v14M5 12h14" />
      </>
    ),
    bell: (
      <>
        <path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9" />
        <path d="M10.3 21a1.94 1.94 0 0 0 3.4 0" />
      </>
    ),
    grid: (
      <>
        <rect x="3" y="3" width="7" height="7" rx="1" />
        <rect x="14" y="3" width="7" height="7" rx="1" />
        <rect x="3" y="14" width="7" height="7" rx="1" />
        <rect x="14" y="14" width="7" height="7" rx="1" />
      </>
    ),
    list: (
      <>
        <path d="M8 6h13M8 12h13M8 18h13" />
        <circle cx="3" cy="6" r="1" />
        <circle cx="3" cy="12" r="1" />
        <circle cx="3" cy="18" r="1" />
      </>
    ),
    users: (
      <>
        <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
        <circle cx="9" cy="7" r="4" />
        <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
        <path d="M16 3.13a4 4 0 0 1 0 7.75" />
      </>
    ),
    swap: (
      <>
        <path d="M16 3l4 4-4 4" />
        <path d="M20 7H4" />
        <path d="M8 21l-4-4 4-4" />
        <path d="M4 17h16" />
      </>
    ),
    settings: (
      <>
        <circle cx="12" cy="12" r="3" />
        <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3h.1a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8v.1a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" />
      </>
    ),
    sparkles: (
      <>
        <path d="M9.94 14.34 12 20l2.06-5.66L20 12l-5.94-2.34L12 4l-2.06 5.66L4 12z" />
      </>
    ),
    activity: (
      <>
        <path d="M22 12h-4l-3 9L9 3l-3 9H2" />
      </>
    ),
    chart: (
      <>
        <path d="M3 3v18h18" />
        <path d="M7 14l4-4 4 4 5-7" />
      </>
    ),
    upload: (
      <>
        <path d="M12 3v12" />
        <path d="m7 8 5-5 5 5" />
        <path d="M5 21h14" />
      </>
    ),
    download: (
      <>
        <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
        <path d="m7 10 5 5 5-5" />
        <path d="M12 15V3" />
      </>
    ),
    sync: (
      <>
        <path d="M21 2v6h-6" />
        <path d="M3 12a9 9 0 0 1 15-6.7L21 8" />
        <path d="M3 22v-6h6" />
        <path d="M21 12a9 9 0 0 1-15 6.7L3 16" />
      </>
    ),
    "log-out": (
      <>
        <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
        <path d="m16 17 5-5-5-5" />
        <path d="M21 12H9" />
      </>
    ),
    "chevron-right": (
      <>
        <path d="m9 18 6-6-6-6" />
      </>
    ),
    "chevron-down": (
      <>
        <path d="m6 9 6 6 6-6" />
      </>
    ),
    "chevron-left": (
      <>
        <path d="m15 18-6-6 6-6" />
      </>
    ),
    check: (
      <>
        <path d="M20 6 9 17l-5-5" />
      </>
    ),
    x: (
      <>
        <path d="M18 6 6 18M6 6l12 12" />
      </>
    ),
    clock: (
      <>
        <circle cx="12" cy="12" r="10" />
        <path d="M12 6v6l4 2" />
      </>
    ),
    calendar: (
      <>
        <rect x="3" y="4" width="18" height="18" rx="2" />
        <path d="M16 2v4M8 2v4M3 10h18" />
      </>
    ),
    star: (
      <path d="m12 2 3.09 6.26L22 9.27l-5 4.87L18.18 22 12 18.27 5.82 22 7 14.14 2 9.27l6.91-1.01z" />
    ),
    "star-fill": (
      <path
        d="m12 2 3.09 6.26L22 9.27l-5 4.87L18.18 22 12 18.27 5.82 22 7 14.14 2 9.27l6.91-1.01z"
        fill="currentColor"
      />
    ),
    "arrow-right": (
      <>
        <path d="M5 12h14" />
        <path d="m12 5 7 7-7 7" />
      </>
    ),
    location: (
      <>
        <path d="M20 10c0 6-8 12-8 12s-8-6-8-12a8 8 0 0 1 16 0z" />
        <circle cx="12" cy="10" r="3" />
      </>
    ),
    bookmark: <path d="m19 21-7-5-7 5V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z" />,
    "bookmark-fill": (
      <path
        d="m19 21-7-5-7 5V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z"
        fill="currentColor"
      />
    ),
    filter: <path d="M22 3H2l8 9.46V19l4 2v-8.54z" />,
    more: (
      <>
        <circle cx="12" cy="12" r="1" />
        <circle cx="19" cy="12" r="1" />
        <circle cx="5" cy="12" r="1" />
      </>
    ),
    edit: (
      <>
        <path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7" />
        <path d="M18.5 2.5a2.12 2.12 0 0 1 3 3L12 15l-4 1 1-4z" />
      </>
    ),
    trash: (
      <>
        <path d="M3 6h18" />
        <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6" />
        <path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" />
      </>
    ),
    alert: (
      <>
        <path d="M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z" />
        <path d="M12 9v4" />
        <path d="M12 17h.01" />
      </>
    ),
    return: (
      <>
        <path d="M3 7v6h6" />
        <path d="M21 17a9 9 0 0 0-15-6.7L3 13" />
      </>
    ),
    qr: (
      <>
        <rect x="3" y="3" width="7" height="7" />
        <rect x="14" y="3" width="7" height="7" />
        <rect x="3" y="14" width="7" height="7" />
        <path d="M14 14h.01M21 21h.01M21 14h.01M14 21h.01M17 17h4v4h-4z" />
      </>
    ),
    home: (
      <>
        <path d="m3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
        <path d="M9 22V12h6v10" />
      </>
    ),
    type: (
      <>
        <polyline points="4 7 4 4 20 4 20 7" />
        <line x1="9" y1="20" x2="15" y2="20" />
        <line x1="12" y1="4" x2="12" y2="20" />
      </>
    ),
    moon: <path d="M12 3a6.5 6.5 0 1 0 9 9 8 8 0 1 1-9-9z" />,
    sun: (
      <>
        <circle cx="12" cy="12" r="4" />
        <path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
      </>
    ),
    headphones: (
      <path d="M3 14v3a2 2 0 0 0 2 2h1a1 1 0 0 0 1-1v-4a1 1 0 0 0-1-1H3a9 9 0 0 1 18 0h-3a1 1 0 0 0-1 1v4a1 1 0 0 0 1 1h1a2 2 0 0 0 2-2v-3" />
    ),
    smartphone: (
      <>
        <rect x="6" y="2" width="12" height="20" rx="2" />
        <path d="M11 18h2" />
      </>
    ),
    offline: (
      <>
        <path d="M17.5 19a4.5 4.5 0 0 0 1.4-8.78A6 6 0 0 0 8.5 8" />
        <path d="M5.3 9.3A6 6 0 0 0 6.5 19h9" />
        <path d="M3 3l18 18" />
      </>
    ),
    minus: <path d="M5 12h14" />,
    "skip-back": (
      <>
        <polygon points="19 20 9 12 19 4 19 20" />
        <line x1="5" y1="19" x2="5" y2="5" />
      </>
    ),
    "skip-fwd": (
      <>
        <polygon points="5 4 15 12 5 20 5 4" />
        <line x1="19" y1="5" x2="19" y2="19" />
      </>
    ),
    cloud: <path d="M17.5 19a4.5 4.5 0 1 0-1.4-8.8A6 6 0 1 0 6 16.6" />,
    database: (
      <>
        <ellipse cx="12" cy="5" rx="9" ry="3" />
        <path d="M3 5v14c0 1.7 4 3 9 3s9-1.3 9-3V5" />
        <path d="M3 12c0 1.7 4 3 9 3s9-1.3 9-3" />
      </>
    ),
    server: (
      <>
        <rect x="2" y="3" width="20" height="8" rx="2" />
        <rect x="2" y="13" width="20" height="8" rx="2" />
        <path d="M6 7h.01M6 17h.01" />
      </>
    ),
    key: (
      <>
        <circle cx="7.5" cy="15.5" r="4.5" />
        <path d="m21 2-9.6 9.6" />
        <path d="m15.5 7.5 3 3L22 7l-3-3" />
      </>
    ),
    shield: (
      <>
        <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
      </>
    ),
    pause: (
      <>
        <rect x="6" y="4" width="4" height="16" rx="1" />
        <rect x="14" y="4" width="4" height="16" rx="1" />
      </>
    ),
    play: <path d="M6 3l14 9-14 9z" />,
    link: (
      <>
        <path d="M10 13a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-1 1" />
        <path d="M14 11a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l1-1" />
      </>
    ),
    external: (
      <>
        <path d="M15 3h6v6" />
        <path d="M10 14 21 3" />
        <path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" />
      </>
    ),
    file: (
      <>
        <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
        <path d="M14 2v6h6" />
      </>
    ),
    package: (
      <>
        <path d="M16.5 9.4 7.5 4.21" />
        <path d="M21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16z" />
        <path d="m3.3 7 8.7 5 8.7-5" />
        <path d="M12 22V12" />
      </>
    ),
    globe: (
      <>
        <circle cx="12" cy="12" r="10" />
        <path d="M2 12h20" />
        <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
      </>
    ),
    google: (
      <>
        <path
          d="M22.5 12.27c0-.86-.07-1.5-.23-2.16H12v3.92h6.04c-.12.99-.78 2.49-2.24 3.5l-.02.14 3.25 2.52.22.02c2.07-1.91 3.25-4.72 3.25-7.94z"
          fill="#4285F4"
          stroke="none"
        />
        <path
          d="M12 23c2.95 0 5.43-.97 7.24-2.65l-3.45-2.68c-.92.65-2.16 1.1-3.79 1.1-2.9 0-5.36-1.91-6.24-4.55l-.13.01-3.39 2.62-.04.12C3.97 20.42 7.66 23 12 23z"
          fill="#34A853"
          stroke="none"
        />
        <path
          d="M5.76 14.22A6.86 6.86 0 0 1 5.39 12c0-.78.13-1.52.36-2.22l-.01-.15L2.31 7l-.11.05A11.04 11.04 0 0 0 1 12c0 1.76.42 3.42 1.2 4.95l3.56-2.73z"
          fill="#FBBC05"
          stroke="none"
        />
        <path
          d="M12 5.27c2.06 0 3.45.89 4.24 1.63l3.1-3.02C17.42 2.08 14.95 1 12 1 7.66 1 3.97 3.58 2.2 7.05L5.75 9.78C6.64 7.14 9.1 5.27 12 5.27z"
          fill="#EA4335"
          stroke="none"
        />
      </>
    ),
  };
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round"
      style={style}
      aria-hidden="true"
    >
      {p[name] || null}
    </svg>
  );
};

const Button = ({
  children,
  variant = "primary",
  size = "md",
  icon,
  iconRight,
  onClick,
  style,
  type,
  disabled,
  full,
}) => {
  const sizes = {
    sm: { padding: "6px 10px", fontSize: 12, gap: 6, h: 30 },
    md: { padding: "8px 14px", fontSize: 13, gap: 8, h: 36 },
    lg: { padding: "11px 18px", fontSize: 14, gap: 9, h: 44 },
  }[size];
  const variants = {
    primary: {
      bg: "var(--accent)",
      color: "var(--accent-fg)",
      border: "transparent",
      hoverBg: "var(--accent-hover)",
    },
    secondary: {
      bg: "var(--bg-elevated)",
      color: "var(--fg-1)",
      border: "var(--border)",
      hoverBg: "var(--bg-hover)",
    },
    ghost: {
      bg: "transparent",
      color: "var(--fg-2)",
      border: "transparent",
      hoverBg: "var(--bg-hover)",
    },
    danger: {
      bg: "var(--error-bg)",
      color: "var(--error-500)",
      border: "transparent",
      hoverBg: "var(--error-bg)",
    },
    soft: {
      bg: "var(--accent-soft)",
      color: "var(--accent)",
      border: "transparent",
      hoverBg: "var(--bg-tint)",
    },
  }[variant];
  const [hov, setHov] = React.useState(false);
  const [press, setPress] = React.useState(false);
  return (
    <button
      type={type || "button"}
      onClick={disabled ? undefined : onClick}
      onMouseEnter={() => setHov(true)}
      onMouseLeave={() => {
        setHov(false);
        setPress(false);
      }}
      onMouseDown={() => setPress(true)}
      onMouseUp={() => setPress(false)}
      disabled={disabled}
      style={{
        display: "inline-flex",
        alignItems: "center",
        justifyContent: "center",
        gap: sizes.gap,
        padding: sizes.padding,
        fontSize: sizes.fontSize,
        fontWeight: 600,
        letterSpacing: "-0.005em",
        background: hov && !disabled ? variants.hoverBg : variants.bg,
        color: variants.color,
        border: `1px solid ${variants.border === "transparent" ? "transparent" : variants.border}`,
        borderRadius: "var(--r-control)",
        cursor: disabled ? "not-allowed" : "pointer",
        opacity: disabled ? 0.45 : 1,
        height: sizes.h,
        width: full ? "100%" : undefined,
        transition:
          "background var(--dur-fast) var(--ease-out), transform var(--dur-fast) var(--ease-out)",
        transform: press
          ? "translateY(0.5px)"
          : hov && !disabled
            ? "translateY(-0.5px)"
            : "translateY(0)",
        whiteSpace: "nowrap",
        fontFamily: "var(--font-sans)",
        ...style,
      }}
    >
      {icon && <Icon name={icon} size={sizes.fontSize + 3} />}
      {children}
      {iconRight && <Icon name={iconRight} size={sizes.fontSize + 3} />}
    </button>
  );
};

const Pill = ({
  children,
  tone = "neutral",
  dot,
  live,
  style,
  size = "md",
}) => {
  const tones = {
    neutral: { bg: "var(--bg-tint)", color: "var(--fg-2)", d: "var(--fg-3)" },
    ok: { bg: "var(--ok-bg)", color: "var(--ok-500)", d: "var(--ok-500)" },
    warn: {
      bg: "var(--warn-bg)",
      color: "var(--warn-fg)",
      d: "var(--warn-500)",
    },
    error: {
      bg: "var(--error-bg)",
      color: "var(--error-500)",
      d: "var(--error-500)",
    },
    info: {
      bg: "var(--info-bg)",
      color: "var(--info-500)",
      d: "var(--info-500)",
    },
    accent: {
      bg: "var(--accent-soft)",
      color: "var(--accent)",
      d: "var(--accent)",
    },
    signal: {
      bg: "var(--error-bg)",
      color: "var(--signal)",
      d: "var(--signal)",
    },
  }[tone];
  const pad = size === "sm" ? "2px 8px" : "3px 10px";
  const fs = size === "sm" ? 10.5 : 11.5;
  return (
    <span
      style={{
        display: "inline-flex",
        alignItems: "center",
        gap: 6,
        padding: pad,
        fontSize: fs,
        fontWeight: 600,
        letterSpacing: "0.005em",
        background: tones.bg,
        color: tones.color,
        borderRadius: "var(--r-pill)",
        whiteSpace: "nowrap",
        border: "1px solid transparent",
        ...style,
      }}
    >
      {live ? (
        <span className="ll-led" style={{ width: 6, height: 6 }} />
      ) : dot ? (
        <span
          style={{
            width: 6,
            height: 6,
            borderRadius: 999,
            background: tones.d,
            flex: "0 0 6px",
          }}
        />
      ) : null}
      {children}
    </span>
  );
};

const Card = ({ children, style, padding, onClick, hoverable }) => {
  const [hov, setHov] = React.useState(false);
  return (
    <div
      onClick={onClick}
      onMouseEnter={() => setHov(true)}
      onMouseLeave={() => setHov(false)}
      style={{
        background: "var(--bg-card)",
        borderRadius: "var(--r-card)",
        border: "1px solid var(--border-subtle)",
        padding: padding ?? "var(--pad-card)",
        boxShadow: hoverable && hov ? "var(--shadow-2)" : "var(--shadow-1)",
        cursor: onClick ? "pointer" : "default",
        transition:
          "box-shadow var(--dur-base) var(--ease-out), transform var(--dur-base) var(--ease-out)",
        transform: hoverable && hov ? "translateY(-2px)" : "translateY(0)",
        ...style,
      }}
    >
      {children}
    </div>
  );
};

const Input = ({
  value,
  onChange,
  placeholder,
  icon,
  full,
  style,
  disabled,
  mono,
}) => (
  <div
    style={{
      display: "flex",
      alignItems: "center",
      gap: 8,
      background: "var(--bg-elevated)",
      borderRadius: "var(--r-input)",
      border: "1px solid var(--border)",
      padding: "8px 12px",
      width: full ? "100%" : undefined,
      opacity: disabled ? 0.6 : 1,
      ...style,
    }}
  >
    {icon && (
      <Icon
        name={icon}
        size={15}
        style={{ color: "var(--fg-3)", flex: "0 0 15px" }}
      />
    )}
    <input
      type="text"
      value={value}
      onChange={(e) => onChange?.(e.target.value)}
      placeholder={placeholder}
      disabled={disabled}
      style={{
        flex: 1,
        minWidth: 0,
        border: 0,
        outline: 0,
        background: "transparent",
        color: "var(--fg-1)",
        fontSize: 13,
        fontFamily: mono ? "var(--font-mono)" : "var(--font-sans)",
      }}
    />
  </div>
);

// toggle switch
const Toggle = ({ on, onChange, size = 20 }) => (
  <button
    onClick={() => onChange?.(!on)}
    style={{
      width: size * 1.8,
      height: size,
      borderRadius: 999,
      border: "none",
      cursor: "pointer",
      padding: 2,
      background: on ? "var(--accent)" : "var(--border-strong)",
      transition: "background var(--dur-base) var(--ease-out)",
      display: "flex",
      alignItems: "center",
      justifyContent: on ? "flex-end" : "flex-start",
    }}
  >
    <span
      style={{
        width: size - 4,
        height: size - 4,
        borderRadius: 999,
        background: "#fff",
        boxShadow: "0 1px 2px rgba(0,0,0,0.3)",
        transition: "all var(--dur-base) var(--ease-out)",
      }}
    />
  </button>
);

// segmented control
const Segmented = ({ value, options, onChange, size = "md" }) => {
  const fs = size === "sm" ? 11.5 : 12.5;
  const pad = size === "sm" ? "5px 10px" : "7px 14px";
  return (
    <div
      style={{
        display: "inline-flex",
        background: "var(--bg-tint)",
        borderRadius: "var(--r-control)",
        padding: 2,
        border: "1px solid var(--border-subtle)",
      }}
    >
      {options.map((o) => {
        const active = value === o.value;
        return (
          <button
            key={o.value}
            onClick={() => onChange?.(o.value)}
            style={{
              padding: pad,
              fontSize: fs,
              fontWeight: 600,
              border: "none",
              cursor: "pointer",
              borderRadius: "calc(var(--r-control) - 1px)",
              fontFamily: "var(--font-sans)",
              background: active ? "var(--bg-elevated)" : "transparent",
              color: active ? "var(--fg-1)" : "var(--fg-3)",
              boxShadow: active ? "var(--shadow-1)" : "none",
              transition: "all var(--dur-fast) var(--ease-out)",
              display: "inline-flex",
              alignItems: "center",
              gap: 6,
            }}
          >
            {o.icon && <Icon name={o.icon} size={fs + 1} />}
            {o.label}
          </button>
        );
      })}
    </div>
  );
};

const Avatar = ({ user, size = 32, style }) => (
  <div
    style={{
      width: size,
      height: size,
      borderRadius: 999,
      background: user.color || "var(--accent)",
      color: "#fff",
      display: "inline-flex",
      alignItems: "center",
      justifyContent: "center",
      fontWeight: 600,
      fontSize: size * 0.42,
      flex: "0 0 auto",
      fontFamily: "var(--font-sans)",
      ...style,
    }}
  >
    {user.avatar || user.name?.[0]}
  </div>
);

const Stars = ({ rating, size = 12 }) => (
  <span style={{ display: "inline-flex", gap: 1, color: "var(--accent)" }}>
    {[0, 1, 2, 3, 4].map((i) => (
      <Icon
        key={i}
        name={i < Math.round(rating) ? "star-fill" : "star"}
        size={size}
      />
    ))}
  </span>
);

// ── BookCover (CSS-generated art) ───────────────────────────────────────────
const BookCover = ({ book, width = 120, ratio = 1.5, style }) => {
  const numW = typeof width === "number" ? width : 140;
  const height = typeof width === "number" ? width * ratio : undefined;
  const [bg, fg] = book.palette || ["#3b2618", "#fbf6e8"];
  const titleSize = Math.max(9, numW * 0.11);
  const authorSize = Math.max(7, numW * 0.06);
  const s = book.style;
  let deco = null;
  if (s === "starfield")
    deco = (
      <svg
        width="100%"
        height="100%"
        viewBox="0 0 100 150"
        preserveAspectRatio="none"
        style={{ position: "absolute", inset: 0, opacity: 0.55 }}
      >
        {Array.from({ length: 38 }).map((_, i) => (
          <circle
            key={i}
            cx={(i * 73) % 100}
            cy={(i * 41) % 150}
            r={0.4 + (i % 5) * 0.2}
            fill={fg}
          />
        ))}
      </svg>
    );
  else if (s === "epic")
    deco = (
      <div
        style={{
          position: "absolute",
          left: "50%",
          top: "55%",
          transform: "translate(-50%,-50%)",
          width: numW * 0.55,
          height: numW * 0.55,
          borderRadius: "50%",
          background: `radial-gradient(circle, ${fg} 0%, transparent 70%)`,
          opacity: 0.35,
        }}
      />
    );
  else if (s === "watercolor")
    deco = (
      <div
        style={{
          position: "absolute",
          inset: 0,
          background: `radial-gradient(ellipse at 30% 70%, ${fg}33, transparent 60%)`,
        }}
      />
    );
  else if (s === "nature")
    deco = (
      <div
        style={{
          position: "absolute",
          bottom: 0,
          left: 0,
          right: 0,
          height: "30%",
          background: `linear-gradient(0deg, ${fg}55, transparent)`,
        }}
      />
    );
  else if (s === "minimal")
    deco = (
      <div
        style={{
          position: "absolute",
          left: numW * 0.1,
          top: numW * 0.18,
          width: numW * 0.18,
          height: 1.5,
          background: fg,
          opacity: 0.7,
        }}
      />
    );
  else if (s === "oreilly" || s === "classic-tech")
    deco = (
      <div
        style={{
          position: "absolute",
          top: 0,
          left: 0,
          right: 0,
          height: numW * 0.18,
          background: fg,
          opacity: 0.95,
        }}
      />
    );
  else if (s === "vintage-tech")
    deco = (
      <div
        style={{
          position: "absolute",
          inset: numW * 0.06,
          border: `1px solid ${fg}88`,
        }}
      />
    );
  else if (s === "portrait")
    deco = (
      <div
        style={{
          position: "absolute",
          left: "50%",
          top: "40%",
          transform: "translate(-50%, -50%)",
          width: numW * 0.5,
          height: numW * 0.5,
          borderRadius: "50%",
          background: `radial-gradient(circle, ${fg}66 0%, ${fg}22 50%, transparent 75%)`,
        }}
      />
    );
  else if (s === "classic")
    deco = (
      <div
        style={{
          position: "absolute",
          inset: numW * 0.06,
          border: `1px solid ${fg}77`,
          padding: numW * 0.06,
          display: "flex",
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        <div style={{ width: "100%", height: 1, background: `${fg}99` }} />
      </div>
    );
  const useBold = s === "bold-type";
  const useSerif = [
    "classic",
    "epic",
    "portrait",
    "watercolor",
    "vintage-tech",
    "oreilly",
  ].includes(s);
  return (
    <div
      style={{
        width,
        height,
        background: bg,
        borderRadius: 3,
        position: "relative",
        overflow: "hidden",
        boxShadow:
          "0 1px 2px rgba(0,0,0,0.2), inset 1px 0 0 rgba(255,255,255,0.06), inset -2px 0 4px rgba(0,0,0,0.2)",
        color: fg,
        flex: "0 0 auto",
        ...style,
      }}
    >
      {deco}
      <div
        style={{
          position: "absolute",
          top: 0,
          bottom: 0,
          left: 0,
          width: 3,
          background: "linear-gradient(90deg, rgba(0,0,0,0.25), transparent)",
        }}
      />
      <div
        style={{
          position: "absolute",
          inset: 0,
          padding: numW * 0.1,
          display: "flex",
          flexDirection: "column",
          justifyContent: useBold ? "center" : "space-between",
        }}
      >
        <div
          style={{
            fontFamily: useSerif
              ? "Newsreader, Georgia, serif"
              : "Plus Jakarta Sans, sans-serif",
            fontSize: useBold ? numW * 0.18 : titleSize,
            fontWeight: useBold ? 800 : useSerif ? 600 : 700,
            lineHeight: 1.05,
            letterSpacing: useSerif ? "0.005em" : "-0.02em",
            color: fg,
            textWrap: "balance",
          }}
        >
          {book.title}
        </div>
        {!useBold && (
          <div
            style={{
              fontSize: authorSize,
              fontWeight: 500,
              color: fg,
              opacity: 0.78,
              letterSpacing: "0.04em",
              textTransform: "uppercase",
            }}
          >
            {book.author?.split(",")[0]}
          </div>
        )}
      </div>
    </div>
  );
};

// ── BookCard — the ONE uniform catalog card used everywhere ─────────────────
// Fixed structure: cover (2:3) + fixed-height title (2 lines) + author + status.
// Every card is identical height for a clean grid.
const BookCard = ({ book, onOpen, requestsEnabled, footer }) => {
  const avail = book.available > 0;
  return (
    <div
      onClick={onOpen}
      style={{
        display: "flex",
        flexDirection: "column",
        cursor: "pointer",
        height: "100%",
      }}
    >
      <BookCover
        book={book}
        width="100%"
        style={{
          width: "100%",
          aspectRatio: "2 / 3",
          height: "auto",
          marginBottom: 10,
        }}
      />
      <div
        style={{
          fontSize: 13.5,
          fontWeight: 600,
          color: "var(--fg-1)",
          lineHeight: 1.3,
          height: 35,
          overflow: "hidden",
          display: "-webkit-box",
          WebkitLineClamp: 2,
          WebkitBoxOrient: "vertical",
          textWrap: "balance",
        }}
      >
        {book.title}
      </div>
      <div
        style={{
          fontSize: 12,
          color: "var(--fg-3)",
          marginTop: 2,
          height: 17,
          overflow: "hidden",
          textOverflow: "ellipsis",
          whiteSpace: "nowrap",
        }}
      >
        {book.author}
      </div>
      <div
        style={{
          marginTop: 8,
          height: 22,
          display: "flex",
          alignItems: "center",
          gap: 6,
        }}
      >
        {footer !== undefined ? (
          footer
        ) : avail ? (
          <Pill tone="ok" size="sm" dot>
            available
          </Pill>
        ) : book.digital > 0 && requestsEnabled ? (
          <Pill tone="info" size="sm" dot>
            request
          </Pill>
        ) : (
          <Pill tone="warn" size="sm" dot>
            all out
          </Pill>
        )}
      </div>
    </div>
  );
};

// shared field for forms / detail rows
const KV = ({ label, value, mono, valueColor }) => (
  <div
    style={{
      display: "flex",
      justifyContent: "space-between",
      alignItems: "baseline",
      gap: 12,
      padding: "6px 0",
    }}
  >
    <span style={{ fontSize: 12.5, color: "var(--fg-2)" }}>{label}</span>
    <span
      className={mono ? "ll-mono" : ""}
      style={{
        fontSize: 12.5,
        color: valueColor || "var(--fg-1)",
        fontWeight: 600,
        textAlign: "right",
      }}
    >
      {value}
    </span>
  </div>
);

const hasAudio = (b) =>
  !!b &&
  ((b.isbn || "").charCodeAt(Math.max(0, (b.isbn || "").length - 2)) || 0) % 5 <
    2;
Object.assign(window, {
  Icon,
  Button,
  Pill,
  Card,
  Input,
  Toggle,
  Segmented,
  Avatar,
  Stars,
  BookCover,
  BookCard,
  KV,
  hasAudio,
});

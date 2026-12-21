/** @type {import('tailwindcss').Config} */
export default {
    darkMode: ["class"],
    content: [
        "./index.html",
        "./src/**/*.{js,ts,jsx,tsx}",
    ],
    theme: {
        extend: {
            fontFamily: {
                sans: [
                    "-apple-system",
                    "BlinkMacSystemFont",
                    '"SF Pro Text"',
                    '"PingFang SC"',
                    '"Segoe UI"',
                    '"Microsoft YaHei UI"',
                    "system-ui",
                    "sans-serif",
                ],
                mono: [
                    '"JetBrains Mono"',
                    '"SF Mono"',
                    "Menlo",
                    "Consolas",
                    '"PingFang SC"',
                    "ui-monospace",
                    "monospace",
                ],
            },
            colors: {
                // Flyme 12 / ShellMate semantic surfaces
                win: "rgb(var(--win) / <alpha-value>)",
                surface: {
                    DEFAULT: "rgb(var(--card) / <alpha-value>)",
                    2: "rgb(var(--card2) / <alpha-value>)",
                    3: "rgb(var(--card3) / <alpha-value>)",
                },
                line: "var(--line)",
                tx: {
                    DEFAULT: "rgb(var(--tx) / <alpha-value>)",
                    2: "rgb(var(--tx2) / <alpha-value>)",
                    3: "rgb(var(--tx3) / <alpha-value>)",
                },
                acc: {
                    DEFAULT: "rgb(var(--acc) / <alpha-value>)",
                    soft: "var(--accs)",
                },
                ok: {
                    DEFAULT: "rgb(var(--ok) / <alpha-value>)",
                    soft: "var(--oks)",
                },
                warn: {
                    DEFAULT: "rgb(var(--warn) / <alpha-value>)",
                    soft: "var(--warns)",
                },
                err: {
                    DEFAULT: "rgb(var(--err) / <alpha-value>)",
                    soft: "var(--errs)",
                },
                scrim: "var(--scrim)",

                // Compatibility aliases
                border: "var(--line)",
                input: "var(--line)",
                ring: "rgb(var(--acc) / <alpha-value>)",
                background: "rgb(var(--win) / <alpha-value>)",
                foreground: "rgb(var(--tx) / <alpha-value>)",
                primary: {
                    DEFAULT: "rgb(var(--acc) / <alpha-value>)",
                    foreground: "#FFFFFF",
                },
                secondary: {
                    DEFAULT: "rgb(var(--card2) / <alpha-value>)",
                    foreground: "rgb(var(--tx) / <alpha-value>)",
                },
                destructive: {
                    DEFAULT: "rgb(var(--err) / <alpha-value>)",
                    foreground: "#FFFFFF",
                },
                muted: {
                    DEFAULT: "rgb(var(--card2) / <alpha-value>)",
                    foreground: "rgb(var(--tx2) / <alpha-value>)",
                },
                accent: {
                    DEFAULT: "rgb(var(--card3) / <alpha-value>)",
                    foreground: "rgb(var(--tx) / <alpha-value>)",
                },
                card: {
                    DEFAULT: "rgb(var(--card) / <alpha-value>)",
                    foreground: "rgb(var(--tx) / <alpha-value>)",
                },
            },
            borderRadius: {
                "3xl": "26px",
                "2xl": "22px",
                card: "18px",
                subcard: "14px",
                xl: "14px",
                lg: "12px",
                control: "11px",
                md: "10px",
                sm: "8px",
                badge: "6px",
            },
            boxShadow: {
                card: "var(--shadow-card)",
                item: "var(--shadow-item)",
                modal: "var(--shadow-modal)",
                thumb: "0 1px 3px rgba(0, 0, 0, 0.2)",
            },
            transitionDuration: {
                fast: "150ms",
                normal: "180ms",
                chrome: "220ms",
            },
            transitionTimingFunction: {
                flyme: "cubic-bezier(0.22, 1, 0.36, 1)",
            },
        },
    },
    plugins: [],
}

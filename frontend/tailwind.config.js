/** @type {import('tailwindcss').Config} */
export default {
  darkMode: 'class',
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        canvas: 'rgb(var(--sk-canvas) / <alpha-value>)',
        surface: 'rgb(var(--sk-surface) / <alpha-value>)',
        surfaceHover: 'rgb(var(--sk-surface-hover) / <alpha-value>)',
        border: 'rgb(var(--sk-border) / <alpha-value>)',
        borderStrong: 'rgb(var(--sk-border-strong) / <alpha-value>)',
        ink: {
          primary: 'rgb(var(--sk-ink-primary) / <alpha-value>)',
          secondary: 'rgb(var(--sk-ink-secondary) / <alpha-value>)',
          muted: 'rgb(var(--sk-ink-muted) / <alpha-value>)',
          subtle: 'rgb(var(--sk-ink-subtle) / <alpha-value>)',
        },
        accent: {
          DEFAULT: 'rgb(var(--sk-accent) / <alpha-value>)',
          solid: 'rgb(var(--sk-accent-solid) / <alpha-value>)',
          hover: 'rgb(var(--sk-accent-hover) / <alpha-value>)',
          fg: 'rgb(var(--sk-accent-fg) / <alpha-value>)',
          text: 'rgb(var(--sk-accent-text) / <alpha-value>)',
        },
        warning: {
          DEFAULT: 'rgb(var(--sk-warning) / <alpha-value>)',
          text: 'rgb(var(--sk-warning-text) / <alpha-value>)',
        },
        danger: {
          DEFAULT: 'rgb(var(--sk-danger) / <alpha-value>)',
          text: 'rgb(var(--sk-danger-text) / <alpha-value>)',
        },
      },
      fontFamily: {
        sans: ['Inter', 'Segoe UI', '"Microsoft YaHei UI"', '"Yu Gothic UI"', 'system-ui', 'sans-serif'],
        mono: ['"JetBrains Mono"', 'Cascadia Code', 'Consolas', 'monospace'],
      },
      fontSize: {
        row: ['0.84375rem', { lineHeight: '1.25rem' }],
        ui: ['0.8125rem', { lineHeight: '1.25rem' }],
        micro: ['0.6875rem', { lineHeight: '1rem' }],
        badge: ['0.625rem', { lineHeight: '0.875rem' }],
      },
    },
  },
  plugins: [],
}

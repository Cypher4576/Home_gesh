/** @type {import('tailwindcss').Config} */
module.exports = {
  content: ["./*.html", "./templates/**/*.html"],
  theme: {
    extend: {
      fontFamily: {
        'display': ['Playfair Display', 'serif'],
        'body': ['Montserrat', 'sans-serif'],
      },
      colors: {
        'forest': {
          50: '#f0fdf4',
          100: '#dcfce7',
          500: '#22c55e',
          600: '#16a34a',
          700: '#15803d',
          800: '#166534',
          900: '#14532d',
        },
        'wood': {
          50: '#fdf8f3',
          100: '#f5e6d3',
          200: '#e8d5c4',
          300: '#d4b896',
          400: '#c4a882',
          500: '#a68a64',
          600: '#8b7355',
          700: '#6b5a45',
          800: '#4a3f31',
          900: '#2d2620',
        }
      }
    }
  },
  plugins: [],
}







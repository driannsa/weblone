import vue from 'eslint-plugin-vue'

// Flat config (§3.9): Vue essentials + a small set of correctness
// rules. Style is prettier's job (see .prettierrc.json), matched
// to the house style so the two never fight.
export default [
  {
    ignores: ['dist/**', 'node_modules/**', 'public/**'],
  },
  ...vue.configs['flat/essential'],
  {
    files: ['src/**/*.{js,vue}'],
    rules: {
      'no-unused-vars': ['warn', { argsIgnorePattern: '^_' }],
      'no-undef': 'off', // browser + bundler globals; vue plugin covers templates
      'vue/multi-word-component-names': 'off', // views are single-word by design
    },
  },
]

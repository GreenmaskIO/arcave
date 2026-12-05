// Local preview of the docs/ tree with the stock Docusaurus theme. The published
// site (greenmaskio.github.io) has its own config and styles.
const path = require('path');

const docsDir = path.resolve(__dirname, '../../docs');

/** @type {import('@docusaurus/types').Config} */
module.exports = {
  title: 'arcave docs preview',
  url: 'http://localhost',
  baseUrl: '/',
  // Links to other products of the site (e.g. /docs/greenmask/) do not exist here.
  onBrokenLinks: 'warn',
  onBrokenAnchors: 'warn',
  markdown: {
    mermaid: true,
    hooks: {
      onBrokenMarkdownLinks: 'throw',
    },
  },
  themes: ['@docusaurus/theme-mermaid'],
  clientModules: [path.join(__dirname, 'src/d3-transition.js')],
  presets: [
    [
      'classic',
      {
        docs: {
          path: docsDir,
          sidebarPath: path.join(docsDir, 'sidebars.json'),
          routeBasePath: '/',
        },
        blog: false,
        pages: false,
        theme: {customCss: path.join(__dirname, 'src/css/custom.css')},
      },
    ],
  ],
  themeConfig: {
    navbar: {title: 'arcave docs preview'},
  },
};

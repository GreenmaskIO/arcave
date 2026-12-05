// mermaid's flowchart tooltips call selection.transition(); `d3` is marked side-effect free,
// so webpack drops the d3-transition import that installs it.
import 'd3-transition';

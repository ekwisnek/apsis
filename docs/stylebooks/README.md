# Apsis candidate stylebooks

Selected direction: **Workbench**, now implemented in the application. The candidate files remain available as design references.

Open [index.html](index.html) directly in a browser. There is no build or server requirement. Keep this directory within the repository: the globe illustration uses the existing bundled NASA Earth image in `web/public/earth/`.

- **Workbench:** balanced blue/slate interface, familiar bordered controls; recommended starting point.
- **Operations:** graphite/amber interface, stronger rules, numeric emphasis.
- **Field Notes:** warm neutral/green interface, more space and reading comfort.

Every candidate includes an Explore preview, an Analysis preview, light/dark switching, typography and component samples, design rules, and explicit tradeoffs. Object selection, filtering, disclosures, and workspace navigation work with synthetic fixture data. The globe is a static illustration; the pause/reset controls only demonstrate their states. Four analysis tools have representative tables; other tools demonstrate navigation state. No propagation, API calls, credentials, or upstream requests occur.

These files are independent of the application build and do not change the running UI. Palette, density, typography, and navigation treatments can be chosen independently. Preview thumbnails show each direction's default theme.

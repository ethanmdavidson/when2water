# TSML

[Timeseries Markup Language (TSML)](https://www.ogc.org/standards/tsml)
is a standard XML encoding for geospatial observations and measurements.
It is one of the formats offered by the NDFD.

XML schema definitions can be found [here](http://schemas.opengis.net/tsml/).

### How to generate go mappings

We use [xgen](https://github.com/xuri/xgen) to generate
the go code for parsing the xml, based on the xsd files.

1. Install xgen: `go install github.com/xuri/xgen/cmd/xgen@latest`
2. Go to tsml folder: `cd when2water/internal/tsml`
3. Run xgen: `xgen -i 'xsd' -o . -l Go`

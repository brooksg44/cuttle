# Sawmill Lumber Sorter: OIP scene

Open this folder in the Open Industry Project desktop app. The cuttle controller in `../cuttle` connects to
OIP's Modbus server (Simulation > PLC Controllers, PLC1, port 5020). The I/O map is `oip_io_map.csv`; the PLC-Lab
addresses are kept.

Press **Play**, then CONTROL ON and START on the panel. Boards leave the saw house, are measured by the scanner
arch, and the PLC sends each to the rack for its length. A board's painted ends match the lane sign.

`parts/user.lumber-sorter` is this project's own part (`../tools/build_sorter_part.py` writes its manifest). Its
Inspector sets which lengths are produced, the scanner mode (Normal: queue of five; Easy: no queue), the speeds,
and shows boards made, stored, missorted and overruns. Select it and press **C** to clear the line and the racks.

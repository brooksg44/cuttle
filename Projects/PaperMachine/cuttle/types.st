(* What travels between blocks. A STRUCT whose fields are named after points can be read and written whole:
   READ_MachineIn, WRITE_PanelOut and so on are generated from these. *)
TYPE
  (* ---- from the field ---- *)
  MachineIn : STRUCT
    M401_Running, P101_Running, XS402_SheetAtReel, ZS403_Threaded : BOOL;
    PT301_Dryer, PT300_Header, ST401_Speed, ZT403_ThreadPct, TT312_Shell2 : REAL;
    True_BasisWeight, True_Moisture : REAL;   (* simulation only: never used for control *)
  END_STRUCT;
  GaugeIn : STRUCT
    QT401_ScanCount : INT;
    QT401_BasisWeight, QT401_Moisture : REAL;
  END_STRUCT;
  PanelIn : STRUCT
    PB_Start, PB_Stop_NC, PB_Thread, PB_Reset, PB_QcsAuto, PB_Decouple, PB_EStop_NC : BOOL;
    PB_WeightUp, PB_WeightDown, PB_MoistUp, PB_MoistDown, PB_LineUp, PB_Break, PB_SimSpeed : BOOL;
  END_STRUCT;

  (* ---- operator settings ---- *)
  Grade : STRUCT
    WeightSP, MoistSP, ProdSP, WeightTol, MoistTol : REAL;
  END_STRUCT;
  Modes : STRUCT
    QcsAuto, WIC_Auto, MIC_Auto, PIC_Auto, ProdAuto, Decouple, SwapPairing : BOOL;
  END_STRUCT;
  Stations : STRUCT
    StockManual, PressManual, SteamManual, SpeedManual : REAL;
  END_STRUCT;
  Tuning : STRUCT
    WIC_Kc, WIC_Ti, MIC_Kc, MIC_Ti, PIC_Kc, PIC_Ti, SIC_Kc, SIC_Ti, WICS_Kc, WICS_Ti, MICS_Kc, MICS_Ti : REAL;
  END_STRUCT;
  Design : STRUCT
    D12, D21, RefStock, RefPress, RefSteam, RefSpeed : REAL;
  END_STRUCT;
  SimSettings : STRUCT
    ScanPeriodSP : REAL;
    SimSpeedSP, NoiseSP : INT;
    Dist_Consistency, Dist_PressDryness, Dist_Header, Dist_Hood : REAL;
  END_STRUCT;
  Limits : STRUCT
    TrimWidth, SettleTimeSP, WetLimitSP, DryLimitSP, ShellHighSP, SteamLimitSP, HeaderLowSP : REAL;
  END_STRUCT;

  (* ---- to the field ---- *)
  MachineCmd : STRUCT
    M401_DriveRunCmd, P101_StockPumpCmd, XV301_SteamOpenCmd, ThreadCmd : BOOL;
  END_STRUCT;
  LoopCmd : STRUCT
    NCV101_Cmd, SCV301_Cmd, SC401_SpeedRef : REAL;
  END_STRUCT;
  SimCmd : STRUCT
    QT401_ScanPeriod : REAL;
    Sim_Speed, Sim_NoisePct : INT;
    Sim_dConsistency, Sim_dDryness, Sim_dHeader, Sim_dHood : REAL;
  END_STRUCT;
  PanelOut : STRUCT
    L_Running, L_Break, L_QcsAuto, L_Decoupled, L_WeightOff, L_MoistOff, L_SteamLimit, L_Trip : BOOL;
    D_WeightSP, D_Weight, D_MoistSP, D_Moist, D_OffSpec, D_Stock, D_PressSP, D_Press, D_Speed, D_Production : REAL;
    D_Step, StackLight : INT;
  END_STRUCT;
END_TYPE

(* What travels between blocks. A STRUCT whose fields are named after points can be read and written whole:
   READ_YardIn, WRITE_UnitCmd(PREFIX := 'U1_') and so on are generated from these. *)
TYPE
  (* ---- from the field ---- *)
  PanelIn : STRUCT
    PB_StationStart, PB_StationStop_NC, ESD1_PB_NC, ESD2_PB_NC, PB_Reset, PB_SetpointUp, PB_SetpointDown : BOOL;
    GD201_Gas, FD202_Fire, SS_LeadUnit2, SS_AutoSequence : BOOL;
  END_STRUCT;
  YardIn : STRUCT
    ZSO101_SV, ZSO102_DV, ZSO103_BV, LSHH110, ZSO105_PSV : BOOL;
    PT100_Upstream, PT101_Suction, PT102_Discharge, PT103_Mainline, FT104_Station, TT105_Discharge, LT110_Scrubber : REAL;
  END_STRUCT;
  UnitIn : STRUCT   (* PREFIX U1_ or U2_ *)
    PB_Start, PB_Stop_NC, ZSO_USV, ZSO_UDV, ZSC_Vent, BE_Flame : BOOL;
    SE_Speed, FT_Flow, PT_Suction, PT_Discharge, VT_Vibration, PT_LubeOil, TT_T5, ZT_ASV : REAL;
  END_STRUCT;

  (* ---- operator settings ---- *)
  LoadSP : STRUCT
    DischargeSP, SuctionMinSP, PIC_Kp, PIC_Ki, SPIC_Kp, SPIC_Ki, OverrideMargin, CapRecycleBand, MinSpeedSP, MaxSpeedSP : REAL;
  END_STRUCT;
  LeadLagSP : STRUCT
    DischargeSP, LagStartBelowSP, LagStartLoadSP, LagStopLoadSP : REAL;
  END_STRUCT;
  StationSP : STRUCT
    PressurizedDP, DVEqualizeSP, DischargeHiAlmSP, DischargeHiSP, DischargeHHSP, DischTempAlarmSP, DischTempTripSP : REAL;
    ScrubberHighSP, DumpOpenSP, DumpCloseSP, Fan1OnSP, Fan1OffSP, Fan2OnSP, Fan2OffSP : REAL;
  END_STRUCT;
  UnitSP : STRUCT
    IdleSpeedSP, VibAlarmSP, VibTripSP, T5AlarmSP, T5TripSP, LubeAlarmSP, LubeTripSP, OverspeedSP : REAL;
  END_STRUCT;
  AscSP : STRUCT
    ASC_Kp, ASC_Ki, ASC_ControlMargin, ASC_RecoveryMargin : REAL;
  END_STRUCT;
  UnitMode : STRUCT   (* PREFIX U1_ or U2_ *)
    ASC_Auto : BOOL;
    ASC_ManualPos : REAL;
  END_STRUCT;

  (* ---- to the field ---- *)
  StationCmd : STRUCT
    SV101_OpenCmd, DV102_OpenCmd, BV103_CloseCmd, BDV104_CloseCmd : BOOL;
  END_STRUCT;
  AuxCmd : STRUCT
    LV110_DumpCmd, E301_Fan1Cmd, E301_Fan2Cmd : BOOL;
  END_STRUCT;
  UnitCmd : STRUCT   (* PREFIX U1_ or U2_ *)
    LubePumpCmd, USV_OpenCmd, UDV_OpenCmd, Vent_CloseCmd, StarterCmd, FuelValveCmd, IgnitorCmd : BOOL;
  END_STRUCT;
  UnitOut : STRUCT   (* PREFIX U1_ or U2_ *)
    SpeedRef, ASV_CloseDemand : REAL;
    L_Running, L_Loaded, L_Alarm, L_Shutdown, L_Recycle : BOOL;
    D_Speed, D_ASV, D_Margin, D_Step, D_FirstOut : INT;
  END_STRUCT;
  PanelOut : STRUCT
    L_StationOnline, L_ESD, L_GasDetected, L_FireDetected, L_ScrubberHigh, L_BypassOpen, L_PSVLifting, L_HighDischarge,
      L_SuctionOverride : BOOL;
    D_Suction, D_Discharge, D_Mainline, D_Flow, D_DischTemp, D_Setpoint, D_Scrubber, D_StationState, StackLight : INT;
  END_STRUCT;

  (* ---- between blocks only ---- *)
  StationTrips : STRUCT   (* what the station imposes on every unit *)
    ESD, ScrubberHH, DischargeHigh, DischTempHigh : BOOL;
  END_STRUCT;
  UnitWants : STRUCT      (* what a unit's sequence asks for; UnitProtection decides *)
    Lube, USV, UDV, VentClose, Starter, Fuel, Ignitor : BOOL;
  END_STRUCT;
END_TYPE

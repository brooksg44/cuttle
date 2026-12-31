(* What travels between blocks. The fields are named after the points, so READ_Switches, for example, reads the
   whole panel and raises one event when any of it changes. *)
TYPE
  Switches : STRUCT
    S0_EStop, S1_ControlOn, S2_ControlOff, S3_Start, S4_Pause, S5_ClearEStop : BOOL;
  END_STRUCT;
  Sensors : STRUCT
    B0_New8ft, B1_New10ft, B2_New12ft, B3_New16ft : BOOL;
    B4_ItemOnEntry8ft, B5_ItemOnEntry10ft, B6_ItemOnEntry12ft, B7_ItemOnEntry16ft : BOOL;
    B8_ItemInStorage8ft, B9_ItemInStorage10ft, B10_ItemInStorage12ft, B11_ItemInStorage16ft : BOOL;
  END_STRUCT;
  SortMotors : STRUCT
    M1_MainTR, M2_TR_8ft, M3_TR_10ft, M4_TR_12ft, M5_TR_16ft : BOOL;
  END_STRUCT;
  ControlLamps : STRUCT
    P0_ControlPL, P2_EStopPL : BOOL;
  END_STRUCT;
END_TYPE

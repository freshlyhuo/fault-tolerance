/*
 * globalconfig.h
 *
 *  Created on: 2026年9月1日
 *      Author: 33158
 *
 *  说明：
 *   1. 本头文件严格按《全局配置202601018.xlsx》逐项对应定义，
 *      全部配置视为一个整体 global_config_t，不再区分静态/动态。
 *   2. 结构体用于 RPC 二进制传输（外层 Base64 包装），调用方必须使用
 *      同一份头文件、同一编译器、同一 ABI 解析，禁止自行重写结构体。
 *   3. 若跨编译器/跨平台传输，需统一 #pragma pack(1) 并用
 *      _Static_assert 校验 sizeof，否则 padding 差异会导致静默错位。
 */

#ifndef SRC_GLOBALCONFIG_H_
#define SRC_GLOBALCONFIG_H_

/* ==================== 通用枚举 ==================== */

/* Excel：mission_phase（LAUNCH/IOC/OPERATIONAL/RETIRED） */
typedef enum {
    MISSION_PHASE_LAUNCH = 0,
    MISSION_PHASE_IOC,
    MISSION_PHASE_OPERATIONAL,
    MISSION_PHASE_RETIRED
} mission_phase_t;

/* Excel：sensor_list[i].device_type */
typedef enum {
    DEVICE_GYRO = 0,          /* 惯组 */
    DEVICE_STAR_TRACKER,      /* 星敏 */
    DEVICE_OPTOELEC,          /* 光电探测 */
    DEVICE_REACTION_WHEEL,    /* 飞轮 */
    DEVICE_THRUSTER,          /* 推进器 */
    DEVICE_THERMAL,           /* 热控 */
    DEVICE_POWER              /* 电源 */
} device_type_t;

/* Excel：modulation_type */
typedef enum {
    MOD_BPSK = 0,
    MOD_QPSK,
    MOD_8PSK
} modulation_type_t;

/* Excel：orbit_type */
typedef enum {
    ORBIT_TYPE_LEO = 0,
    ORBIT_TYPE_SSO,
    ORBIT_TYPE_GEO,
    ORBIT_TYPE_MEO
} orbit_type_t;

/* Excel：atmosphere_model */
typedef enum {
    ATMOS_MODEL_NONE = 0,
    ATMOS_MODEL_JACCHIA,
    ATMOS_MODEL_MSIS
} atmosphere_model_t;

/* Excel：processing.mode（原始数据/识别/跟踪） */
typedef enum {
    PROC_MODE_RAW = 0,
    PROC_MODE_IDENTIFY,
    PROC_MODE_TRACK
} processing_mode_t;

/* Excel：processing.output_format（RAW/JPEG） */
typedef enum {
    OUTPUT_FORMAT_RAW = 0,
    OUTPUT_FORMAT_JPEG
} output_format_t;

/* Excel：processing.downlink_priority（low/normal/high） */
typedef enum {
    PRIORITY_LOW = 0,
    PRIORITY_NORMAL,
    PRIORITY_HIGH
} downlink_priority_t;


/*
 ==================== 1. 服务路由域 ====================
 Excel：服务ID-URL关系映射表 / 配置发布主题表
#define MAX_SERVICE_ROUTES 16
#define MAX_CFG_DISTRIB    16

 Excel：服务ID-URL关系映射表
typedef struct {
    int8_t service_id;       服务ID
    char   vsoa_url[64];     接收通信服务转发数据的RPC URL
                             * vsoa://<ip>:<port>/<server_name>
} service_route_entry_t;

 Excel：配置发布主题表
typedef struct {
    int8_t config_id;        配置ID
    char   publish_url[64];  配置发布的URL
} cfg_distrib_entry_t;

 服务路由域总结构
 * 注：route_count / cfg_count 为 Excel 未列的必要元数据，
 *     用于标识数组中有效条目数，必须与数组同步更新。
typedef struct {
    service_route_entry_t routes[MAX_SERVICE_ROUTES];   服务ID-URL关系映射表
    uint8_t               route_count;

    cfg_distrib_entry_t   cfg_map[MAX_CFG_DISTRIB];     配置发布主题表
    uint8_t               cfg_count;
} config_service_routing_t;
*/


/* ==================== 2. 系统身份域 ==================== */

/* Excel：capabilities.compute.* */
typedef struct {
    char    architecture[32];     /* compute.architecture 星载计算架构 */
    uint8_t fpga_reconfigurable;  /* compute.fpga_reconfigurable 是否支持FPGA重构 */
    uint8_t ai_accelerator;       /* compute.ai_accelerator 是否具备AI推力加速能力 */
} compute_cap_t;

/* Excel：capabilities.mobility.* */
typedef struct {
    uint8_t orbit_control;         /* mobility.orbit_control 是否具备轨道控制能力 */
    uint8_t proximity_ops;         /* mobility.proximity_ops 是否支持近距操作 */
    uint8_t attitude_control_mode; /* mobility.attitude_control_mode
                                    * 姿态控制模式，0=三轴稳定，1=自旋等 */
} mobility_cap_t;

/* Excel：capabilities.payload.* */
typedef struct {
    uint8_t optical_imaging;       /* payload.optical_imaging 是否有光学成像载荷 */
    uint8_t rf_monitoring;         /* payload.rf_monitoring 是否有RF检测载荷 */
} payload_cap_t;

/* Excel：capabilities.comms.* */
typedef struct {
    uint8_t s_band;                /* comms.s_band 是否支持S波段通信 */
    uint8_t ka_band;               /* comms.ka_band 是否支持Ka波段通信 */
    uint8_t inter_satellite_link;  /* comms.inter_satellite_link 是否具备星间链路能力 */
} comms_cap_t;

/* Excel：capabilities.safety.* */
typedef struct {
    uint8_t anti_jam;              /* safety.anti_jam 是否有抗干扰能力 */
    uint8_t deorbit_capability;    /* safety.deorbit_capability 是否有主动离轨能力 */
    uint8_t anti_tamper;           /* safety.anti_tamper 是否具备防篡改/防恶意注入能力 */
} safety_cap_t;

/* Excel：系统身份 */
typedef struct {
    int16_t         spacecraft_id;          /* 卫星唯一标识 */
    char            spacecraft_name[32];    /* 卫星名称 */
    char            mission_id[16];         /* 任务代号 */
    mission_phase_t mission_phase;          /* 任务阶段 LAUNCH/IOC/OPERATIONAL/RETIRED */
    char            fsw_version[24];        /* 平台基线版本，用于故障溯源 */
    char            config_set_version[24]; /* 地面确认配置版本 */
    uint32_t        launch_date;            /* 发射日期，YYYYMMDD（Excel: date） */

    compute_cap_t   compute;                /* capabilities.compute.* */
    mobility_cap_t  mobility;               /* capabilities.mobility.* */
    payload_cap_t   payload;                /* capabilities.payload.* */
    comms_cap_t     comms;                  /* capabilities.comms.* */
    safety_cap_t    safety;                 /* capabilities.safety.* */
} config_system_identity_t;


/* ==================== 3. 硬件安装标定域 ==================== */
#define MAX_SENSORS 20

/* Excel：电力系统标定 */
typedef struct {
    float bus_voltage_nominal_V;    /* 母线电压 */
    float battery_capacity_Wh;      /* 电池容量 */
    float solar_array_area_sqm;     /* 太阳翼面积 */
    float sa_deploy_angle_threshold;/* 展开阈值 */
} config_power_calib_t;

/* Excel：姿态控制系统标定 / 惯组参数 */
typedef struct {
    float gyro_bias_dps[3];     /* gyro_bias_dps 陀螺仪偏零 */
    float accel_bias_mg[3];     /* accel_bias_mg 加速度计偏零 */
    float scale_factor;         /* scale_factor 尺度因子 */
    float install_matrix[3][3]; /* install_matrix 安装矩阵 */
} imu_calib_t;

/* Excel：姿态控制系统标定 / 星敏参数 */
typedef struct {
    float install_matrix[3][3];   /* install_matrix 安装矩阵 */
    float boresight_offset_mm[3]; /* boresight_offset_mm 光轴偏移 */
    float fov_deg[2];             /* fov_deg 视场角 */
} star_tracker_calib_t;

/* Excel：姿态控制系统标定 / 光电探测参数 */
typedef struct {
    float camera_fov_deg;             /* 相机视场角 */
    float camera_detection_range_km;  /* 相机探测距离 */
    float laser_detection_range_km;   /* 激光探测距离 */
    float install_matrix[3][3];       /* 安装矩阵（相机系→本体系） */
    float angle_measurement_error_deg;/* 测角误差 */
    float ranging_error_m;            /* 测距误差 */
} opto_calib_t;

/* Excel：姿态控制系统标定 / 飞轮 */
typedef struct {
    float wheel_max_rpm;        /* 最大允许转速 */
    float wheel_max_h;          /* 最大允许角动量 */
    float install_matrix[3][3]; /* 安装矩阵 */
    float wheel_max_torque;     /* 最大输出力矩 */
} wheel_calib_t;

/* Excel：推进系统标定 */
typedef struct {
    float    min_pulse_width_ms;           /* 最小点火脉宽 */
    float    vector_boresight[3];          /* 推力器安装矢量 */
    uint32_t grouping_logic;               /* 推力器分组逻辑（Excel: object，
                                            * 以位图/枚举编码落为 uint32_t） */
    float    max_thrust_N;                 /* 最大推力 */
    float    thrust_accuracy_percent;      /* 推力精度 */
    float    pressure_sensor_range_kPa;    /* 压力传感器量程 */
    float    pressure_regulator_setpoint_kPa; /* 压力调节器设定值 */
} propulsion_calib_t;

/* Excel：热控制系统标定 */
typedef struct {
    float radiator_area_sqm;       /* 散热器面积 */
    float radiator_emissivity;     /* 发射率 */
    float heater_power_W;          /* 加热器功率 */
    float temp_sensor_accuracy_C;  /* 温度传感器精度 */
} thermal_calib_t;

/* Excel：通信系统标定 */
typedef struct {
    float             frequency_MHz;         /* 工作频率 */
    modulation_type_t modulation_type;       /* 调制类型 */
    float             max_tx_power_dbm;      /* 最大发射功率 */
    float             antenna_gain_dBi;      /* 天线增益 */
    float             pointing_tolerance_deg;/* 指向容差 */
    int32_t           uplink_bitrate_bps;    /* 上行速率（Excel: int） */
    int32_t           downlink_bitrate_bps;  /* 下行速率（Excel: int） */
} comm_calib_t;

/* Excel：载荷标定 / 光学相机 */
typedef struct {
    float max_exposure_ms;        /* 最大曝光时间，ms */
    float max_gain_db;            /* 最大增益，dB */
    float max_compression_ratio;  /* 最大压缩率 */
    float install_matrix[3][3];   /* 相机安装矩阵 */
    float camera_fov_deg;         /* 相机视场角 */
} optical_payload_calib_t;

/* Excel：载荷标定 / 雷达 */
typedef struct {
    float max_range_km;               /* 最大探测距离，km */
    float min_range_km;               /* 最小探测距离，km */
    float resolution_m;               /* 分辨率，m */
    float radar_install_matrix[3][3]; /* 雷达安装矩阵 */
    float beam_pointing_angle_deg;    /* 波束视轴指向角 */
    float offset_from_cog_km[3];      /* 质心偏移量（天线相位中心相对卫星质心） */
} radar_payload_calib_t;

/* Excel：硬件设备总配置 / sensor_list[i] */
typedef struct {
    int8_t        device_id;   /* 硬件设备唯一ID */
    device_type_t device_type; /* 硬件设备类型 */
    uint8_t       is_present;  /* 是否存在（用于硬件重构或故障屏蔽） */
} sensor_item_t;

/* Excel：硬件安装标定（总结构） */
typedef struct {
    /* 平台固有参数 */
    float mass_dry_kg;                /* 干质量，kg */
    float com_offset_body_mm[3];      /* 质心在本体坐标系偏移 X/Y/Z，mm */
    float inertia_tensor_kgm2[3][3];  /* 转动惯量矩阵 */

    /* 硬件设备总配置 */
    sensor_item_t sensor_list[MAX_SENSORS]; /* sensor_list[i] */
    uint8_t       sensor_count;             /* Excel 未列，必要元数据 */

    /* 各子系统标定 */
    config_power_calib_t    power;           /* 电力系统标定 */
    imu_calib_t             imu;             /* 惯组参数 */
    star_tracker_calib_t    star_tracker;    /* 星敏参数 */
    opto_calib_t            opto;            /* 光电探测参数 */
    wheel_calib_t           wheel;           /* 飞轮 */
    propulsion_calib_t      propulsion;      /* 推进系统标定 */
    thermal_calib_t         thermal;         /* 热控制系统标定 */
    comm_calib_t            comm;            /* 通信系统标定 */
    optical_payload_calib_t optical_payload; /* 载荷标定 / 光学相机 */
    radar_payload_calib_t   radar_payload;   /* 载荷标定 / 雷达 */
} config_hardware_calib_t;


/* ==================== 4. 轨道基准与环境常数域 ==================== */

/* Excel：参考轨道要素 */
typedef struct {
    float        semi_major_axis_km; /* 标称半长轴，km */
    float        eccentricity;       /* 偏心率 */
    float        inclination_deg;    /* 倾角 */
    orbit_type_t orbit_type;         /* 轨道类型 */
} reference_orbit_t;

/* Excel：地球常量 */
typedef struct {
    float              mu_earth_km3s2;  /* 地球引力常数 */
    float              earth_radius_km; /* 地球平均半径，km */
    atmosphere_model_t atmosphere_model;/* 大气模型选择 */
} earth_constants_t;

/* Excel：时间系统 */
typedef struct {
    int32_t leap_seconds;       /* 闰秒数 */
    int32_t utc_offset_seconds; /* UTC偏移，s */
} time_system_t;

/* Excel：轨道基准与环境常数（总结构） */
typedef struct {
    reference_orbit_t reference_orbit; /* 参考轨道要素 */
    earth_constants_t earth;           /* 地球常量 */
    time_system_t     time;            /* 时间系统 */
} config_orbit_env_t;


/* ==================== 5. 在轨可调运行参数域 ==================== */

/* Excel：遥测与下行调度 */
typedef struct {
    int32_t beacon_period_ms;            /* 信标帧周期，ms */
    int32_t hk_period_ms;                /* 全遥测下行周期，ms */
    int32_t max_downlink_bytes_per_pass; /* 单次过境下行数据量上限，bytes */
} telemetry_sched_t;

/* Excel：通信链路参数 */
typedef struct {
    float tx_power_dbm; /* 下行发射功率，dBm */
} comm_link_t;

/* Excel：推进器控制 */
typedef struct {
    float delta_v_max_mps_per_pulse;   /* 单次点火允许最大速度增量，m/s */
    float prop_heater_on_threshold_C;  /* 推进开启加热阈值 */
    float prop_heater_off_threshold_C; /* 推进停止加热阈值 */
    float prop_pressure_threshold_kPa; /* 推进压力阈值，kPa */
    float stationkeep_threshold_km;    /* 轨道保持阈值，km */
} propulsion_control_t;

/* Excel：电源管理 */
typedef struct {
    int32_t battery_critical_pct;  /* 电池临界电量百分比，% */
    int32_t battery_low_pct;       /* 低电量百分比，% */
    int32_t battery_charge_target; /* 充电目标百分比，% */
    float   heater_on_temp_C;      /* 加热器开启温度 */
    float   heater_off_temp_C;     /* 加热器关闭温度 */
} power_mgmt_t;

/* Excel：热控管理 / temp_limits 单条 */
typedef struct {
    uint8_t device_id;    /* 对应硬件设备ID */
    float   limit_low_C;  /* 最低允许温度 */
    float   limit_high_C; /* 最高允许温度 */
} temp_limit_t;

/* Excel：热控管理 / temp_limits（object，落为定长数组 + 计数） */
typedef struct {
    temp_limit_t temp_limits[8];   /* 各关键设备的温度工作范围 */
    uint8_t      temp_limit_count; /* Excel 未列，必要元数据 */
} thermal_mgmt_t;

/* Excel：在轨可调运行参数（总结构） */
typedef struct {
    telemetry_sched_t    telemetry;          /* 遥测与下行调度 */
    comm_link_t          comm_link;          /* 通信链路参数 */
    propulsion_control_t propulsion_control; /* 推进器控制 */
    power_mgmt_t         power_mgmt;         /* 电源管理 */
    thermal_mgmt_t       thermal_mgmt;       /* 热控管理 */
} config_operational_t;


/* ==================== 6. 任务载荷配置域 ==================== */

/* Excel：当前任务标识 */
typedef struct {
    char     current_plan_id[32];  /* 当前激活的任务计划ID */
    uint64_t plan_activation_time; /* 计划激活时间（星上时间戳，Excel: timestamp） */
    uint64_t plan_expiry_time;     /* 计划过期时间（星上时间戳） */
} mission_id_t;

/* Excel：光学成像参数 */
typedef struct {
    float    exposure_ms;       /* 当前曝光时间，ms（Excel: timestamp，按 ms 数值处理） */
    float    gain_db;           /* 当前增益（Excel: int，保留 float 以兼容 dB 小数） */
    float    compression_ratio; /* 当前压缩率（Excel: object，落为 float 比值） */
    uint32_t roi;               /* 聚焦区域（Excel: object，落为 ROI 编码） */
    uint8_t  auto_exposure;     /* 是否启用自动曝光 */
} camera_params_t;

/* Excel：激光/雷达探测参数 */
typedef struct {
    float max_range_m;       /* 当前任务最大探测距离，m */
    float scan_frequency_hz; /* 扫描频率，Hz */
} lidar_params_t;

/* Excel：射频检测参数 */
typedef struct {
    float center_freq_mhz; /* 中心检测频率，MHz */
    float bandwidth_mhz;   /* 检测带宽，MHz */
} rf_params_t;

/* Excel：数据处理与输出 */
typedef struct {
    processing_mode_t   mode;             /* 处理模式：原始数据/识别/跟踪 */
    output_format_t     output_format;    /* 输出格式：RAW/JPEG */
    downlink_priority_t downlink_priority;/* 下行优先级：low/normal/high */
} data_processing_t;

/* Excel：任务载荷配置（总结构） */
typedef struct {
    mission_id_t      mission;    /* 当前任务标识 */
    camera_params_t   camera;     /* 光学成像参数 */
    lidar_params_t    lidar;      /* 激光/雷达探测参数 */
    rf_params_t       rf;         /* 射频检测参数 */
    data_processing_t processing; /* 数据处理与输出 */
} config_mission_t;


/* ==================== 顶层全局配置结构 ==================== */
/* 字段顺序严格按 Excel 章节顺序 */
typedef struct {
    //config_service_routing_t routing;     /* 1. 服务路由域 */
    config_system_identity_t identity;    /* 2. 系统身份域 */
    config_hardware_calib_t  hardware;    /* 3. 硬件安装标定域 */
    config_orbit_env_t       orbit_env;   /* 4. 轨道基准与环境常数域 */
    config_operational_t     operational; /* 5. 在轨可调运行参数域 */
    config_mission_t         mission;     /* 6. 任务载荷配置域 */
} global_config_t;


/* ==================== 配置项枚举 ==================== */
/* 顺序与 Excel 章节一致；每一项对应一个可独立查询的最小单元 */
typedef enum {
    /* 整体 */
    CONFIG_ITEM_ALL = 0,                        /* global_config_t */

    /* 1. 服务路由域
    CONFIG_ITEM_ROUTING,                         config_service_routing_t
    CONFIG_ITEM_ROUTING_SERVICE_URL,             service_route_entry_t[MAX_SERVICE_ROUTES]
    CONFIG_ITEM_ROUTING_SERVICE_URL_COUNT,       uint8_t
    CONFIG_ITEM_ROUTING_CFG_PUBLISH,             cfg_distrib_entry_t[MAX_CFG_DISTRIB]
    CONFIG_ITEM_ROUTING_CFG_PUBLISH_COUNT,       uint8_t */

    /* 2. 系统身份域 */
    CONFIG_ITEM_IDENTITY,                       /* config_system_identity_t */
    CONFIG_ITEM_IDENTITY_COMPUTE,               /* compute_cap_t */
    CONFIG_ITEM_IDENTITY_MOBILITY,              /* mobility_cap_t */
    CONFIG_ITEM_IDENTITY_PAYLOAD,               /* payload_cap_t */
    CONFIG_ITEM_IDENTITY_COMMS,                 /* comms_cap_t */
    CONFIG_ITEM_IDENTITY_SAFETY,                /* safety_cap_t */

    /* 3. 硬件安装标定域 */
    CONFIG_ITEM_HARDWARE,                       /* config_hardware_calib_t */
    CONFIG_ITEM_HW_SENSOR_LIST,                 /* sensor_item_t[MAX_SENSORS] */
    CONFIG_ITEM_HW_SENSOR_COUNT,                /* uint8_t */
    CONFIG_ITEM_HW_POWER,                       /* config_power_calib_t */
    CONFIG_ITEM_HW_IMU,                         /* imu_calib_t */
    CONFIG_ITEM_HW_STAR_TRACKER,                /* star_tracker_calib_t */
    CONFIG_ITEM_HW_OPTO,                        /* opto_calib_t */
    CONFIG_ITEM_HW_WHEEL,                       /* wheel_calib_t */
    CONFIG_ITEM_HW_PROPULSION,                  /* propulsion_calib_t */
    CONFIG_ITEM_HW_THERMAL,                     /* thermal_calib_t */
    CONFIG_ITEM_HW_COMM,                        /* comm_calib_t */
    CONFIG_ITEM_HW_OPTICAL_PAYLOAD,             /* optical_payload_calib_t */
    CONFIG_ITEM_HW_RADAR_PAYLOAD,               /* radar_payload_calib_t */

    /* 4. 轨道基准与环境常数域 */
    CONFIG_ITEM_ORBIT_ENV,                      /* config_orbit_env_t */
    CONFIG_ITEM_ORBIT_REFERENCE,                /* reference_orbit_t */
    CONFIG_ITEM_EARTH,                          /* earth_constants_t */
    CONFIG_ITEM_TIME,                           /* time_system_t */

    /* 5. 在轨可调运行参数域 */
    CONFIG_ITEM_OPERATIONAL,                    /* config_operational_t */
    CONFIG_ITEM_OPERATIONAL_TELEMETRY,          /* telemetry_sched_t */
    CONFIG_ITEM_OPERATIONAL_COMM_LINK,          /* comm_link_t */
    CONFIG_ITEM_OPERATIONAL_PROPULSION,         /* propulsion_control_t */
    CONFIG_ITEM_OPERATIONAL_POWER,              /* power_mgmt_t */
    CONFIG_ITEM_OPERATIONAL_THERMAL,            /* thermal_mgmt_t */
    CONFIG_ITEM_OPERATIONAL_THERMAL_TEMP_LIMITS,      /* temp_limit_t[8] */
    CONFIG_ITEM_OPERATIONAL_THERMAL_TEMP_LIMIT_COUNT, /* uint8_t */

    /* 6. 任务载荷配置域 */
    CONFIG_ITEM_MISSION,                        /* config_mission_t */
    CONFIG_ITEM_MISSION_ID,                     /* mission_id_t */
    CONFIG_ITEM_MISSION_CAMERA,                 /* camera_params_t */
    CONFIG_ITEM_MISSION_LIDAR,                  /* lidar_params_t */
    CONFIG_ITEM_MISSION_RF,                     /* rf_params_t */
    CONFIG_ITEM_MISSION_PROCESSING,             /* data_processing_t */

    CONFIG_ITEM_MAX
} config_item_id_t;


#endif /* SRC_GLOBALCONFIG_H_ */

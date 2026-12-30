#include <stdio.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdbool.h>
#include <pthread.h>
#include <time.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <unistd.h>
#include <errno.h>
#include <dirent.h>
#include <fcntl.h>
#include "globalconfig.h"
#include "vsoa_server.h"
#include "vsoa_parser.h"
#include "vsoa_platform.h"
#include "vsoa_client.h"
#include "vsoa_cliauto.h"
#include "base64.h"
#include "yyjson.h"
#include <SylixOS.h>
#include <netinet/in.h>
#include <stdint.h>
#include <arpa/inet.h>
#define SERVER_COUNT 1
#ifndef _MSC_VER
#include <unistd.h>
#endif
#include <errno.h>
#ifdef SYLIXOS
#include <sys/vproc.h>
#endif

#ifdef _MSC_VER
#define SLEEP(ms) Sleep(ms)
#else
#define SLEEP(ms) usleep((ms) * 1000)
#endif

static vsoa_client_auto_t *cliauto[SERVER_COUNT] = {NULL};                          /*  自动客户端            */
static vsoa_client_t *client[SERVER_COUNT] = {NULL};                                /*  VSOA客户端句柄        */
volatile bool connected[SERVER_COUNT] = {false};

static void onconn(void *arg, vsoa_client_auto_t *cliauto, bool connect, const char *info) {
    int idx = (int)(intptr_t)arg;
    if (connect) {
        connected[idx] = true;
        printf("Server %d connected: %s\n", idx, info ? info : "no info");
    } else {
        connected[idx] = false;
        printf("Server %d disconnected\n", idx);
    }
}

/*********************************************************************************************************
** 函数名称: query_global_config_item
** 功能描述: 同步调用配置管理服务 /get_global_config 查询指定配置项
** 参    数: cli       已连接的 VSOA 客户端句柄
**          sync      当前线程的同步器（vsoa_client_sync_create 创建，线程内复用）
**          item      配置项枚举（必须用枚举名，禁止硬编码数字）
**          out       输出缓冲区，指向对应结构体
**          out_size  输出缓冲区大小，必须为 sizeof(对应结构体)
** 返 回 值: 0 成功 / -1 入参错误 / -2 请求构造失败 / -3 RPC 调用失败
**          -4 应答为空 / -5 JSON 解析失败 / -6 长度或 ABI 不匹配 / -7 Base64 解码失败
*********************************************************************************************************/
static int query_global_config_item(vsoa_client_t *cli,
                                    vsoa_client_sync_call_t *sync,
                                    config_item_id_t item,
                                    void *out,
                                    size_t out_size)
{
    if (!cli || !sync || !out || out_size == 0) {
        return -1;
    }

    /* ---------- 1. 构造请求 {"item_id":N} ---------- */
    char req_buf[64];
    int  req_len = snprintf(req_buf, sizeof(req_buf),
                            "{\"item_id\":%d}", (int)item);
    if (req_len <= 0 || (size_t)req_len >= sizeof(req_buf)) {
        return -2;
    }

    vsoa_url_t url = {0};
    url.url     = "/get_global_config";
    url.url_len = strlen(url.url);

    vsoa_payload_t req = {0};
    req.param     = req_buf;
    req.param_len = (size_t)req_len;

    /* ---------- 2. 同步 RPC 调用 ---------- */
    vsoa_header_t *vsoa_hdr = NULL;

    struct timespec timeout;
    clock_gettime(CLOCK_REALTIME, &timeout);
    timeout.tv_sec += 3;                /* 3 秒超时；若 API 不接受此参数则传 NULL 用默认 */

    if (!vsoa_client_sync_call(cli, VSOA_CLIENT_RPC_METHOD_GET, &url, &req,
                               sync, &vsoa_hdr, &timeout)) {
        printf("[cfg] sync call fail, item=%d\n", (int)item);
        return -3;
    }
    if (!vsoa_hdr) {
        printf("[cfg] server not reply, item=%d\n", (int)item);
        return -4;
    }

    /* ---------- 3. 取出应答 payload ---------- */
    vsoa_payload_t reply = {0};
    vsoa_parser_get_payload(vsoa_hdr, &reply);

    if (!reply.param || reply.param_len == 0) {
        printf("[cfg] reply empty, item=%d\n", (int)item);
        return -4;
    }

    /* ---------- 4. 解析应答 JSON ---------- */
    yyjson_doc *doc = yyjson_read(reply.param, reply.param_len, 0);
    if (!doc) {
        printf("[cfg] reply not json\n");
        return -5;
    }

    yyjson_val *root   = yyjson_doc_get_root(doc);
    yyjson_val *v_ret  = yyjson_obj_get(root, "ret");
    yyjson_val *v_len  = yyjson_obj_get(root, "len");
    yyjson_val *v_data = yyjson_obj_get(root, "data");

    if (!v_ret || !yyjson_is_int(v_ret)) {
        yyjson_doc_free(doc);
        return -5;
    }

    int32_t code = (int32_t)yyjson_get_int(v_ret);
    if (code != 0) {
        printf("[cfg] server ret=%d, item=%d\n", code, (int)item);
        yyjson_doc_free(doc);
        return -5;
    }

    if (!v_len || !yyjson_is_uint(v_len) ||
        !v_data || !yyjson_is_str(v_data)) {
        printf("[cfg] reply field invalid\n");
        yyjson_doc_free(doc);
        return -5;
    }

    uint64_t    data_len = (uint64_t)yyjson_get_uint(v_len);
    const char *b64      = yyjson_get_str(v_data);
    size_t      b64_len  = strlen(b64);

    /* ---------- 5. 长度严格校验（ABI 唯一防线） ---------- */
    if (data_len != (uint64_t)out_size) {
        printf("[cfg] ABI mismatch: server len=%llu, local sizeof=%zu\n",
               (unsigned long long)data_len, out_size);
        yyjson_doc_free(doc);
        return -6;
    }

    /* ---------- 6. Base64 解码 ---------- */
    size_t   dec_len = 0;
    uint8_t *raw     = base64_decode(b64, b64_len, &dec_len);
    if (!raw) {
        printf("[cfg] base64_decode fail\n");
        yyjson_doc_free(doc);
        return -7;
    }

    if (dec_len != (size_t)data_len) {
        printf("[cfg] decode len mismatch: got %zu expect %llu\n",
               dec_len, (unsigned long long)data_len);
        free(raw);
        yyjson_doc_free(doc);
        return -7;
    }

    /* ---------- 7. 拷贝到调用方结构体 ---------- */
    memcpy(out, raw, dec_len);

    free(raw);
    yyjson_doc_free(doc);
    return 0;
}
void* client_thread(void *arg)
{
    /* 服务器地址 */
    const char *servers[SERVER_COUNT] = {
            "127.0.0.1:10012",     /* 配置管理服务 10012 */
    };

    /* 同步器：线程级对象，本线程内创建并复用 */
    vsoa_client_sync_call_t *sync = NULL;

    (void)arg;

    /* ---------- 0. 创建同步器 ---------- */
    sync = vsoa_client_sync_create(true);
    if (!sync) {
        fprintf(stderr, "Failed to create sync caller\n");
        return NULL;
    }

    /* ---------- 1. 创建并启动每个 server 对应的 client auto ---------- */
    for (int i = 0; i < SERVER_COUNT; ++i) {
        cliauto[i] = vsoa_client_auto_create(NULL, NULL);
        if (!cliauto[i]) {
            fprintf(stderr, "Failed to create vsoa_client_auto for server %d\n", i);
            goto cleanup;
        }

        if (!vsoa_client_auto_setup(cliauto[i], onconn, (void *)(intptr_t)i)) {
            fprintf(stderr, "Cannot register connect callback for server %d: %s (%d)\n",
                    i, strerror(errno), errno);
            vsoa_client_auto_delete(cliauto[i]);
            cliauto[i] = NULL;
            goto cleanup;
        }

        /* 启动客户端机器人，自动连接服务端 */
        if (!vsoa_client_auto_start(cliauto[i], servers[i], NULL, NULL, 0, 1000, 1000, 1000)) {
            fprintf(stderr, "Failed to start vsoa_client_auto for server %d\n", i);
            vsoa_client_auto_delete(cliauto[i]);
            cliauto[i] = NULL;
            goto cleanup;
        }

        client[i] = vsoa_client_auto_handle(cliauto[i]);
    }

    printf("start client success\n");

    /* 等待自动客户端完成首次连接（onconn 回调会把 connected[0] 置 true） */
    sleep(2);

    /* ---------- 2. 业务逻辑：查询 CONFIG_ITEM_ORBIT_ENV ---------- */
    {
        config_orbit_env_t env;
        memset(&env, 0, sizeof(env));

        int rc = query_global_config_item(client[0], sync,
                                          CONFIG_ITEM_ORBIT_ENV,
                                          &env, sizeof(env));
        if (rc == 0) {
            printf("[cfg] orbit_env ok\n");
            printf("  earth: mu=%.3f km3/s2, Re=%.3f km, atmos_model=%d\n",
                   env.earth.mu_earth_km3s2,
                   env.earth.earth_radius_km,
                   (int)env.earth.atmosphere_model);
            printf("  orbit: a=%.3f km, e=%.6f, i=%.3f deg, type=%d\n",
                   env.reference_orbit.semi_major_axis_km,
                   env.reference_orbit.eccentricity,
                   env.reference_orbit.inclination_deg,
                   (int)env.reference_orbit.orbit_type);
            printf("  time : leap=%d s, utc_offset=%d s\n",
                   env.time.leap_seconds,
                   env.time.utc_offset_seconds);
        } else {
            printf("[cfg] query orbit_env fail, rc=%d\n", rc);
        }
    }

    /* ---------- 3. 客户端主循环 ---------- */
    while (true) {
        SLEEP(1000);
    }

cleanup:
    /* 清理客户端资源 */
    for (int i = 0; i < SERVER_COUNT; ++i) {
        if (cliauto[i]) {
            vsoa_client_auto_stop(cliauto[i]);
            vsoa_client_auto_delete(cliauto[i]);
            cliauto[i] = NULL;
        }
    }

    /* 同步器销毁：若你们 SDK 提供对应接口则取消注释，否则按 true 参数的
     * 语义由线程退出时自动回收（示例代码中亦未显式销毁）。
     *  vsoa_client_sync_delete(sync);
     */
    (void)sync;

    return NULL;
}
int main (int argc, char **argv)
{
    pthread_t  client_tid;

    // 创建客户端线程
    if (pthread_create(&client_tid, NULL, client_thread, NULL) != 0) {
        fprintf(stderr, "Failed to create client thread\n");
        return -1;
    }

    // 等待服务端启动
    sleep(2);

    // 等待线程结束（实际上会一直运行）
    pthread_join(client_tid, NULL);

    printf("Program exited.\n");
    return 0;
}

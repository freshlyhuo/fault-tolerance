#include "base64.h"

//  Base64编码表
static const char b64_table[] =
    "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

// Base64解码表
static const unsigned char b64_decode_table[] = {
    0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
    0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
    0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x3E, 0xFF, 0xFF, 0xFF, 0x3F,
    0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3A, 0x3B, 0x3C, 0x3D, 0xFF, 0xFF, 0xFF, 0x00, 0xFF, 0xFF,
    0xFF, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x0E,
    0x0F, 0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
    0xFF, 0x1A, 0x1B, 0x1C, 0x1D, 0x1E, 0x1F, 0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28,
    0x29, 0x2A, 0x2B, 0x2C, 0x2D, 0x2E, 0x2F, 0x30, 0x31, 0x32, 0x33, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF
};

/******************************************************************
 * @brief    Base64编码
 * @param    data   输入数据指针
 * @param    len    输入数据长度
 * @return   动态分配的base64字符串，使用后需要free
 ******************************************************************/
char* base64_encode(const uint8_t* data, size_t len)
{
    if (!data || len == 0) {
        return NULL;
    }

    // 计算输出长度
    size_t olen = 4 * ((len + 2) / 3);
    char* out = (char*)malloc(olen + 1);
    if (!out) {
        return NULL;
    }

    size_t i, j;
    for (i = 0, j = 0; i < len;) {
        // 读取3个字节
        uint32_t octet_a = i < len ? data[i++] : 0;
        uint32_t octet_b = i < len ? data[i++] : 0;
        uint32_t octet_c = i < len ? data[i++] : 0;

        // 组合成24位
        uint32_t triple = (octet_a << 16) | (octet_b << 8) | octet_c;

        // 转换为4个Base64字符
        out[j++] = b64_table[(triple >> 18) & 0x3F];
        out[j++] = b64_table[(triple >> 12) & 0x3F];

        if (i > len + 1) {
            out[j++] = '=';
        } else {
            out[j++] = b64_table[(triple >> 6) & 0x3F];
        }

        if (i > len) {
            out[j++] = '=';
        } else {
            out[j++] = b64_table[triple & 0x3F];
        }
    }

    out[olen] = '\0';
    return out;
}

/******************************************************************
 * @brief    Base64解码
 * @param    data   Base64字符串
 * @param    len    Base64字符串长度
 * @param    out_len 输出数据长度指针
 * @return   动态分配的二进制数据，使用后需要free
 ******************************************************************/
uint8_t* base64_decode(const char* data, size_t len, size_t* out_len)
{
    if (!data || len == 0 || len % 4 != 0) {
        if (out_len) *out_len = 0;
        return NULL;
    }

    // 计算输出长度
    size_t olen = (len / 4) * 3;
    if (data[len - 1] == '=') olen--;
    if (data[len - 2] == '=') olen--;

    uint8_t* out = (uint8_t*)malloc(olen + 1);
    if (!out) {
        if (out_len) *out_len = 0;
        return NULL;
    }

    size_t i, j;
    uint32_t triple = 0;
    int bits = 0;

    for (i = 0, j = 0; i < len; i++) {
        unsigned char c = data[i];
        if (c == '=') break;

        unsigned char val = b64_decode_table[(unsigned char)c];
        if (val == 0xFF) {
            // 无效字符
            free(out);
            if (out_len) *out_len = 0;
            return NULL;
        }

        triple = (triple << 6) | val;
        bits += 6;

        if (bits >= 8) {
            bits -= 8;
            out[j++] = (triple >> bits) & 0xFF;
        }
    }

    if (out_len) *out_len = j;
    out[j] = '\0'; // 可选：添加字符串结束符，便于调试

    return out;
}

/******************************************************************
 * @brief    Base64解码（自动处理字符串长度）
 * @param    data   Base64字符串（以null结尾）
 * @param    out_len 输出数据长度指针
 * @return   动态分配的二进制数据，使用后需要free
 ******************************************************************/
uint8_t* base64_decode_str(const char* data, size_t* out_len)
{
    if (!data) {
        if (out_len) *out_len = 0;
        return NULL;
    }
    return base64_decode(data, strlen(data), out_len);
}

//此处附使用demo
/*
// base64编码
char *b64_str = base64_encode((const uint8_t *)&gnssTele, sizeof(GNSS_Base_t));
printf("Base64 result: %s\n", b64_str);
yyjson_mut_obj_add_str(doc, root, "data", b64_str);
*/

/* base64 解码
yyjson_val *val_data = yyjson_obj_get(root, "data");
if (val_data && yyjson_is_str(val_data)) {
    const char *b64_str = yyjson_get_str(val_data);
    printf("%s", b64_str);
    size_t decode_len;
    uint8_t *decoded = base64_decode_str(b64_str, &decode_len);
    if (decoded && decode_len == sizeof(GNSS_Base_t)) {
        GNSS_Base_t *gnss_data = (GNSS_Base_t *)decoded;
// 使用解码后的数据... gnss_data 拿到原结构体数据
        GNSS_Base_t gnss_data;  // 直接声明结构体变量
        memcpy(&gnss_data, decoded, sizeof(GNSS_Base_t));
        }
*/

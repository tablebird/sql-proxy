## 接口列表

1. 认证接口 请求地址 POST  https://sqlpara.5upay.com/authenticate  请求表单参数 username 和 password，请求的返回header中会有set-cookie 设置cooke
2. 实例接口 请求地址 GET https://sqlpara.5upay.com/group/user_all_instances/?tag_codes%5B%5D=can_read
返回body内容如下

```json
 {
"status": 0,
"msg": "ok",
"data": [
{
    "id": 200,
    "type": "master",
    "db_type": "mysql",
    "instance_name": "ajb-pro-mysql-federated"
},...]}
```

3. 数据库接口 请求地址 GET https://sqlpara.5upay.com/instance/instance_resource/?instance_name=ajb-pro-mysql-federated&resource_type=database， 请求参数中的instance_name 为实例接口中返回的instance_name
返回的body内容如下

```json
{"status": 0, "msg": "ok", "data": ["cht_federated", "federated"]}
```

4. 数据库表接口 请求地址 GET https://sqlpara.5upay.com/instance/instance_resource/?instance_name=ajb-pro-mysql-federated&db_name=federated&resource_type=table， 请求参数中的instance_name 为实例接口中返回的instance_name，db_name 为数据库接口中返回的数据库名称
返回的body内容如下

```json
{
    "status": 0,
    "msg": "ok",
    "data": [
        "accnt_account",
        "accnt_account_frozen_record",
        "accnt_account_history",
        "accnt_account_history_snapshot",
        "accnt_account_manage_history",
        "accnt_account_provider",
        "accnt_account_serial",
        "accnt_account_snapshot",
        "accnt_account_snapshot_history",
        "accnt_adjust_apply_record",
        .......
    ]
}
```

5. 查看表结构接口 请求地址 POST https://sqlpara.5upay.com/instance/describetable/，请求表单内容如下
   instance_name=ajb-pro-mysql-federated&db_name=federated&schema_name=&tb_name=accnt_account
    请求参数中的instance_name 为实例接口中返回的instance_name，db_name 为数据库接口中返回的数据库名称，tb_name 为数据库表接口中返回的表名称
返回的body内容如下

```json
{
    "status": 0,
    "msg": "ok",
    "data": {
        "full_sql": "show create table `accnt_account`;",
        "is_execute": false,
        "checked": null,
        "is_masked": false,
        "query_time": "",
        "mask_rule_hit": false,
        "mask_time": "",
        "warning": null,
        "error": null,
        "error_code": null,
        "is_critical": false,
        "rows": [
            [
                "accnt_account",
                "CREATE TABLE `accnt_account` (\n  `id` char(32) NOT NULL,\n  `ACCOUNT_NO` varchar(32) NOT NULL COMMENT '\u8d26\u6237\u7f16\u53f7',\n  `ACCOUNT_TYPE` varchar(32) NOT NULL COMMENT '\u8d26\u6237\u7c7b\u578b',\n  `CUSTOMER_NO` varchar(32) NOT NULL COMMENT '\u8d26\u6237\u6301\u6709\u4eba',\n  `STATUS` varchar(32) NOT NULL COMMENT '\u8d26\u6237\u72b6\u6001',\n  `STATUS_CODE` int NOT NULL COMMENT '\u8d26\u6237\u72b6\u6001\u7801',\n  `BALANCE` decimal(13,2) NOT NULL DEFAULT '0.00' COMMENT '\u8d26\u6237\u4f59\u989d',\n  `BALANCE_SIGN` varchar(50) DEFAULT NULL COMMENT '\u8d26\u6237\u4f59\u989d\u7b7e\u540d',\n  `CURRENCY_ENUM` varchar(16) DEFAULT NULL COMMENT '\u5e01\u79cd',\n  `PROVIDER_ID` varchar(32) DEFAULT NULL COMMENT '\u8d26\u6237\u63d0\u4f9b\u65b9',\n  `TRADE_PASSWORD` varchar(32) DEFAULT NULL COMMENT '\u4ea4\u6613\u5bc6\u7801',\n  `WITHDRAW_AMOUNT` decimal(13,2) NOT NULL DEFAULT '0.00' COMMENT '\u53ef\u63d0\u73b0\u989d\u5ea6',\n  `FREEZE_AMOUNT` decimal(13,2) NOT NULL DEFAULT '0.00' COMMENT '\u51bb\u7ed3\u989d\u5ea6',\n  `ACC_HIS_SERIAL` bigint NOT NULL DEFAULT '0' COMMENT '\u8d26\u6237\u5386\u53f2\u6d41\u6c34\u987a\u5e8f\u53f7',\n  `MANAGE_SERIAL` bigint NOT NULL DEFAULT '0' COMMENT '\u8d26\u6237\u7ba1\u7406\u987a\u5e8f\u53f7',\n  `FROZEN_SERIAL` bigint NOT NULL DEFAULT '0' COMMENT '\u51bb\u7ed3\u89e3\u51bb\u8bb0\u5f55\u987a\u5e8f\u53f7',\n  `VERSION` bigint DEFAULT NULL COMMENT '\u7248\u672c\u53f7',\n  `CREATE_DATE` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '\u521b\u5efa\u65f6\u95f4',\n  `SNAPSHOT_DATE` datetime DEFAULT NULL COMMENT '\u6700\u8fd1\u5feb\u7167\u65e5\u671f',\n  `REMARK` varchar(200) DEFAULT NULL COMMENT '\u5907\u6ce8',\n  `FIXED_CAUTION_MONEY` decimal(13,2) DEFAULT '0.00',\n  `CYCLED_CAUTION_MONEY` decimal(13,2) DEFAULT '0.00',\n  `YDAY_BALANCE` decimal(13,2) DEFAULT '0.00',\n  `LAST_TRX_DATE` datetime DEFAULT NULL,\n  `CLOSE_DATE` datetime DEFAULT NULL,\n  `FROZEN_REAL_AMOUNT` decimal(13,2) NOT NULL DEFAULT '0.00' COMMENT '\uff08\u53f8\u6cd5\uff09\u51bb\u7ed3\u91d1\u989d',\n  `SHADOWACCOUNT_STATUS` varchar(30) DEFAULT 'SHADOWACCOUNT_DISABLE' COMMENT '\u5f71\u5b50\u8d26\u6237\u72b6\u6001',\n  `last_update_time` datetime DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '\u6700\u540e\u52a8\u8d26\u65f6\u95f4',\n  PRIMARY KEY (`id`) USING BTREE,\n  UNIQUE KEY `IND_ACCNT_NO` (`ACCOUNT_NO`) USING BTREE,\n  KEY `IND_ACCNT_CUST_NO` (`CUSTOMER_NO`) USING BTREE\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='\u8d44\u91d1\u8d26\u6237\u8868'"
            ]
        ],
        "column_list": [
            "Table",
            "Create Table"
        ],
        "column_type": [
            "VAR_STRING",
            "VAR_STRING"
        ],
        "status": null,
        "affected_rows": 1
    }
}
```

6. 表字段接口 请求地址 GET https://sqlpara.5upay.com/instance/instance_resource/?instance_name=ajb-pro-mysql-federated&db_name=federated&schema_name=&tb_name=accnt_account&resource_type=column 请求参数中的instance_name 为实例接口中返回的instance_name，db_name 为数据库接口中返回的数据库名称，table_name 为数据库表接口中返回的表名称
返回的body内容如下

```json
{
    "status": 0,
    "msg": "ok",
    "data": [
        "id",
        "ACCOUNT_NO",
        "ACCOUNT_TYPE",
        "CUSTOMER_NO",
        "STATUS",
        "STATUS_CODE",
        "BALANCE",
        "BALANCE_SIGN",
        "CURRENCY_ENUM",
        "PROVIDER_ID",
        "TRADE_PASSWORD",
        "WITHDRAW_AMOUNT",
        "FREEZE_AMOUNT",
        "ACC_HIS_SERIAL",
        "MANAGE_SERIAL",
        "FROZEN_SERIAL",
        "VERSION",
        "CREATE_DATE",
        "SNAPSHOT_DATE",
        "REMARK",
        "FIXED_CAUTION_MONEY",
        "CYCLED_CAUTION_MONEY",
        "YDAY_BALANCE",
        "LAST_TRX_DATE",
        "CLOSE_DATE",
        "FROZEN_REAL_AMOUNT",
        "SHADOWACCOUNT_STATUS",
        "last_update_time"
    ]
}
```

7. 查询接口 请求地址 POST https://sqlpara.5upay.com/query/
请求表单内容如下
instance_name=ajb-pro-mysql-federated&db_name=federated&schema_name=&tb_name=accnt_account&sql=select * from accnt_account
返回的body内容如下

```json
{
    "status": 0,
    "msg": "ok",
    "data": {
        "full_sql": "select * from webox_wallet w limit 1;",
        "is_execute": false,
        "checked": null,
        "is_masked": false,
        "query_time": 0.010873,
        "mask_rule_hit": false,
        "mask_time": "",
        "warning": null,
        "error": null,
        "error_code": null,
        "is_critical": false,
        "rows": [
            [
                "4899916401202932015",
                "20207161594885828489",
                "890004808",
                "1594885828489",
                "2c95e00073555a1c017356a099890456",
                "DRR9BxbV/1jCRZ66KcBZib5AiqqAA7EcnAZxvD9OyqA=$",
                "IDCARD",
                "a01o7TltbTsmiYLcLYYOOKYRMgQKs5qBxRbT0o/3sQ33UKByP8MqqZHKw5EO+qlG$",
                "5DORzEiSxlmpIkOnrxf5HFSI6D8SfwGYnUqyJOrMkb4=$",
                "ONE",
                "SILENCE",
                "SUCCESS",
                "2020-07-16 15:57:12",
                "SUCCESS",
                "2020-07-16 15:57:12",
                "2021-12-31 06:47:33",
                "\u902f*\u8d85",
                "3729***218",
                "152***8535",
                2,
                "4f1d71a0ffac04b8a760e57fbf452d46",
                "fd026f32aefefc5959f6efd6b94c680e",
                "f43c8f4b55d91fad87bc4a3d2235a87a",
                "MALE",
                "A",
                "CHN",
                null,
                null,
                "172.21.209.136",
                "F8-63-3F-69-9E-D4",
                0,
                "",
                null,
                null,
                "1268482985313832960",
                "1987-09-12",
                null,
                null,
                "2020-07-16 15:57:12",
                "INIT",
                null
            ]
        ],
        "column_list": [
            "id",
            "order_id",
            "merchant_id",
            "merchant_user_id",
            "user_member_id",
            "name",
            "id_card_type",
            "id_card_no",
            "mobile",
            "account_type",
            "status",
            "id_card_rz_status",
            "auth_date_time",
            "operator_rz_status",
            "create_date_time",
            "last_update_time",
            "name_desc",
            "id_card_no_desc",
            "mobile_desc",
            "auth_times",
            "name_md5",
            "id_card_no_md5",
            "mobile_md5",
            "sex",
            "profession",
            "nationality",
            "address",
            "id_card_validity",
            "ip",
            "mac",
            "risk_score",
            "nickName",
            "email",
            "user_type",
            "user_id",
            "birth_day",
            "risk_level",
            "prof_type",
            "last_trx_date",
            "person_rz_status",
            "province"
        ],
        "column_type": [
            "STRING",
            "VAR_STRING",
            "STRING",
            "VAR_STRING",
            "STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "DATETIME",
            "VAR_STRING",
            "DATETIME",
            "DATETIME",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "LONG",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "DATETIME",
            "VAR_STRING",
            "VAR_STRING",
            "LONG",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "VAR_STRING",
            "DATE",
            "VAR_STRING",
            "VAR_STRING",
            "DATETIME",
            "VAR_STRING",
            "VAR_STRING"
        ],
        "status": null,
        "affected_rows": 1,
        "seconds_behind_master": null,
        "priv_check": true
    }
}
```
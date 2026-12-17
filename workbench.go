package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var workbenchTools = []API{
	{ID: "unitcost", Name: "单位价格", Group: "生活数据", Icon: "单", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入总价和件数，计算平均单价。"},
	{ID: "bulkcost", Name: "批量采购额", Group: "生活数据", Icon: "批", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入单价和采购数量，计算总额。"},
	{ID: "pricecut", Name: "降价比例", Group: "生活数据", Icon: "降", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "根据原价和新价返回降价百分数，涨价时为负。"},
	{ID: "markup", Name: "成本加价率", Group: "生活数据", Icon: "成", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入成本和售价，计算相对成本的加价百分数。"},
	{ID: "breakeven", Name: "保本销量", Group: "生活数据", Icon: "保", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入固定成本与每件贡献额，向上取整估算保本件数。"},
	{ID: "daysstock", Name: "库存覆盖天数", Group: "生活数据", Icon: "库", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入库存数量与日均用量，返回可用完整天数。"},
	{ID: "stockgap", Name: "补货缺口", Group: "生活数据", Icon: "补", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入目标库存与当前库存，返回非负差额。"},
	{ID: "weightedtime", Name: "行驶时长", Group: "生活数据", Icon: "行", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入距离公里及平均时速，计算所需分钟数。"},
	{ID: "speedavg", Name: "平均车速", Group: "生活数据", Icon: "平", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入里程公里和耗时分钟，返回公里每小时。"},
	{ID: "drivingrange", Name: "剩余续航估算", Group: "生活数据", Icon: "剩", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入剩余燃油升数和每百公里耗油升数，估算剩余里程公里。"},
	{ID: "tripfuel", Name: "行程耗油量", Group: "生活数据", Icon: "行", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入里程公里和百公里油耗，推算总升数。"},
	{ID: "batterytime", Name: "电池理论续航", Group: "生活数据", Icon: "电", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入电池容量瓦时和功率瓦，返回理想续航分钟数。"},
	{ID: "downloadtime", Name: "下载时长", Group: "生活数据", Icon: "下", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入文件大小兆字节和带宽兆比特每秒，按十进制估算秒数。"},
	{ID: "videoamount", Name: "视频文件大小", Group: "生活数据", Icon: "视", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入视频时长分钟和总码率兆比特每秒，估算十进制兆字节。"},
	{ID: "bandwidthavg", Name: "平均带宽", Group: "生活数据", Icon: "平", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入传输量十进制GB和用时分钟，返回Mbps。"},
	{ID: "timelapse", Name: "延时摄影时长", Group: "生活数据", Icon: "延", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入照片张数和输出帧率，计算成片秒数。"},
	{ID: "pixelcount", Name: "图像像素总数", Group: "生活数据", Icon: "图", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入宽高像素，计算百万像素值。"},
	{ID: "scaleprint", Name: "印刷宽度", Group: "生活数据", Icon: "印", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入像素和每英寸像素数，计算实际宽度厘米。"},
	{ID: "paintneed", Name: "涂料用量", Group: "生活数据", Icon: "涂", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入面积和每升覆盖面积，返回升数与整升采购量。"},
	{ID: "cartons", Name: "包装箱估算", Group: "生活数据", Icon: "包", Field: "两个正数用英文逗号分隔，范围 0.000001 至 1000000", Sample: "120,30", Desc: "输入件数和每箱容量，计算所需箱数及剩余空位。"},
	{ID: "rectdiag", Name: "矩形对角线", Group: "数值分析", Icon: "矩", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "根据矩形长宽返回对角线长度。"},
	{ID: "rhombus", Name: "菱形参数", Group: "数值分析", Icon: "菱", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入两条对角线长度，返回面积与周长。"},
	{ID: "parallelogram", Name: "平行四边形面积", Group: "数值分析", Icon: "平", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入底边和对应高求面积。"},
	{ID: "rightin", Name: "直角三角形内切圆", Group: "数值分析", Icon: "直", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入两直角边求内切圆半径。"},
	{ID: "rightangles", Name: "直角三角形锐角", Group: "数值分析", Icon: "直", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入两直角边，返回其所对的两个锐角度数。"},
	{ID: "isosceles", Name: "等腰三角形参数", Group: "数值分析", Icon: "等", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入底边和高，返回腰长、面积及周长。"},
	{ID: "slopeangle", Name: "坡度计算", Group: "数值分析", Icon: "坡", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入水平距离和垂直高度，返回坡度百分数及倾角度数。"},
	{ID: "annulus", Name: "圆环面积", Group: "数值分析", Icon: "圆", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入两个半径，返回两圆之间的面积。"},
	{ID: "sector", Name: "扇形面积", Group: "数值分析", Icon: "扇", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入半径和圆心角度，按可多圈的扫过面积计算。"},
	{ID: "arclen", Name: "圆弧长度", Group: "数值分析", Icon: "圆", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入半径和角度，返回弧长。"},
	{ID: "arcdegree", Name: "圆心角", Group: "数值分析", Icon: "圆", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入半径和弧长，计算圆心角度数。"},
	{ID: "capsule", Name: "胶囊体积", Group: "数值分析", Icon: "胶", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入半径和中间圆柱段长度，计算含两端半球的体积。"},
	{ID: "torussurface", Name: "圆环面面积", Group: "数值分析", Icon: "圆", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入管中心轨迹半径及管截面半径，要求前者较大。"},
	{ID: "torusvolume", SEODesc: "根据圆环主半径和管截面半径计算圆环体积，主半径须大于管截面半径。", Name: "圆环体积", Group: "数值分析", Icon: "圆", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入管中心轨迹半径及管截面半径，要求前者较大。"},
	{ID: "pyramid", Name: "正四棱锥体积", Group: "数值分析", Icon: "正", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入底边长及垂直高度，计算体积。"},
	{ID: "pyramidsurface", Name: "正四棱锥表面积", Group: "数值分析", Icon: "正", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入底边长和垂直高度，计算含底面的总面积。"},
	{ID: "prism", Name: "正三棱柱体积", Group: "数值分析", Icon: "正", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入正三角形边长和柱高，计算体积。"},
	{ID: "hexprism", Name: "正六棱柱体积", Group: "数值分析", Icon: "正", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入正六边形边长及柱高，计算体积。"},
	{ID: "ellipsoid", Name: "旋转椭球体积", Group: "数值分析", Icon: "旋", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入赤道半径和极半径，计算体积。"},
	{ID: "ellipsefocus", Name: "椭圆焦距", Group: "数值分析", Icon: "椭", Field: "两个正数用逗号分隔，范围 0.000001 至 1000000", Sample: "6,4", Desc: "输入两条半轴长度，返回两个焦点之间距离。"},
	{ID: "monthstart", Name: "月初日期", Group: "日期工具", Icon: "月", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回当月第一天。"},
	{ID: "monthend", Name: "月末日期", Group: "日期工具", Icon: "月", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回当月最后一天。"},
	{ID: "monthmid", Name: "月中日期", Group: "日期工具", Icon: "月", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回当月中间一天，偶数天时取较早日期。"},
	{ID: "monthpassed", Name: "当月已过天数", Group: "日期工具", Icon: "当", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回当月已完整过去的天数，不含输入日。"},
	{ID: "monthordinal", Name: "月内自然周序号", Group: "日期工具", Icon: "月", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "按周一开始的自然周计算本月第几周，月初不足一周算第一周。"},
	{ID: "monthweekends", Name: "当月休息日数", Group: "日期工具", Icon: "当", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回本月周六和周日总数，不计调休。"},
	{ID: "firstmonday", Name: "月内首个周一", Group: "日期工具", Icon: "月", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "计算本月第一个星期一。"},
	{ID: "lastfriday", Name: "月内最后周五", Group: "日期工具", Icon: "月", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "计算本月最后一个星期五。"},
	{ID: "prevweekday", Name: "上月对应星期", Group: "日期工具", Icon: "上", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回上月与当天星期和月内出现次数相同的日期，不存在则返回空字符串。"},
	{ID: "nextweekday", Name: "下月对应星期", Group: "日期工具", Icon: "下", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回下月与当天星期和月内出现次数相同的日期，不存在则返回空字符串。"},
	{ID: "quarterleft", Name: "季度剩余天数", Group: "日期工具", Icon: "季", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回本季度结束前剩余天数，不含当天。"},
	{ID: "quarterdays", Name: "季度天数", Group: "日期工具", Icon: "季", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "计算当前季度的总天数。"},
	{ID: "quarterprogress", Name: "季度完成比例", Group: "日期工具", Icon: "季", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回截至当日的季度进度百分数。"},
	{ID: "yearweeks", Name: "年内完整周数", Group: "日期工具", Icon: "年", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "从一月一日起计算截至当天经过的完整七天周期。"},
	{ID: "yearweekends", Name: "全年周末天数", Group: "日期工具", Icon: "全", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "统计当年周六、周日总天数，不计调休。"},
	{ID: "yeardays", Name: "公历全年天数", Group: "日期工具", Icon: "公", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回输入日期所在年份的天数。"},
	{ID: "decaderange", Name: "年代范围", Group: "日期工具", Icon: "年", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "统计当前十年区间的起止年份。"},
	{ID: "centurynum", Name: "公历世纪", Group: "日期工具", Icon: "公", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "从公元一年开始计算世纪编号。"},
	{ID: "bjdayunix", Name: "北京日时间戳", Group: "日期工具", Icon: "北", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回固定东八区当天零点至次日零点的秒时间戳，右端不含。"},
	{ID: "isoweekkey", Name: "标准周编号", Group: "日期工具", Icon: "标", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Sample: "2026-12-16", Desc: "返回包含周所属年份的周标识。"},
	{ID: "wordslist", Name: "空白分词列表", Group: "文本整理", Icon: "空", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "按连续空白分词并保持顺序。"},
	{ID: "wordlength", Name: "分词长度", Group: "文本整理", Icon: "分", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "按空白分词，返回各词码点数。"},
	{ID: "wordunique", Name: "去重词汇表", Group: "文本整理", Icon: "去", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "保留首次出现，大小写敏感。"},
	{ID: "wordpairs", Name: "相邻词组", Group: "文本整理", Icon: "相", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "提取连续两个词形成的词组。"},
	{ID: "wordreverse", Name: "词序反转", Group: "文本整理", Icon: "词", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "按空白分词后逆序拼接。"},
	{ID: "wordlong", Name: "最长词汇", Group: "文本整理", Icon: "最", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "按字符数返回首个最长词。"},
	{ID: "wordshort", Name: "最短词汇", Group: "文本整理", Icon: "最", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "按字符数返回首个最短词。"},
	{ID: "letteronly", Name: "提取字母", Group: "文本整理", Icon: "提", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "仅保留各语言的字母及汉字。"},
	{ID: "digitsonly", Name: "提取数字字符", Group: "文本整理", Icon: "提", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "提取所有十进制数字字符。"},
	{ID: "symbolonly", Name: "提取符号字符", Group: "文本整理", Icon: "提", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "保留数学符号、货币符号等符号类别。"},
	{ID: "punctonly", Name: "提取标点", Group: "文本整理", Icon: "提", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "提取全部标点字符并保留出现顺序。"},
	{ID: "asciionly", Name: "提取可打印ASCII", Group: "文本整理", Icon: "提", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "保留空格和可打印半角字符。"},
	{ID: "nonascii", Name: "提取非ASCII", Group: "文本整理", Icon: "提", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "提取非ASCII字符并保留原顺序。"},
	{ID: "trimrightlines", Name: "清理行尾空白", Group: "文本整理", Icon: "清", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "逐行移除末尾空白，保留缩进。"},
	{ID: "trimleftlines", Name: "清理行首空白", Group: "文本整理", Icon: "清", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "按行删除开头空白，保留尾部空白。"},
	{ID: "paragraphs", Name: "空行分段", Group: "文本整理", Icon: "空", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "将一行以上空白行作为分段符。"},
	{ID: "tabs2spaces", Name: "制表符展开", Group: "文本整理", Icon: "制", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "每个制表符固定替换成四个空格。"},
	{ID: "windowslines", Name: "转换为CRLF", Group: "文本整理", Icon: "转", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "将换行符统一为回车和换行组合。"},
	{ID: "unixlines", Name: "转换为LF", Group: "文本整理", Icon: "转", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "将换行符统一为单个换行符。"},
	{ID: "charoffset", Name: "字符字节位置", Group: "文本整理", Icon: "字", Field: "可含换行的 UTF-8 文本", Sample: "Go 语言 2026\nAPI  目录\nGo 语言 2026", Desc: "返回每个字符起始字节的零基偏移。"},
	{ID: "rowkeys", Name: "对象字段并集", Group: "开发工具", Icon: "对", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "汇总所有记录的字段并排序。"},
	{ID: "rowcommon", Name: "公共字段列表", Group: "开发工具", Icon: "公", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "返回每条记录都存在的字段。"},
	{ID: "rowmissing", Name: "缺失字段报告", Group: "开发工具", Icon: "缺", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "逐行返回未提供的字段名称。"},
	{ID: "rowcounts", Name: "字段覆盖数量", Group: "开发工具", Icon: "字", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "统计每个字段存在的行数。"},
	{ID: "rowtypes", Name: "字段类型报告", Group: "开发工具", Icon: "字", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "逐字段统计各JSON类型数量。"},
	{ID: "rowcolumns", Name: "记录转列集", Group: "开发工具", Icon: "记", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "按字段收集数组值，缺失补空值。"},
	{ID: "rowmatrix", Name: "记录转二维表", Group: "开发工具", Icon: "记", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "按字段排序，首行输出表头，缺失补空值。"},
	{ID: "rowplain", Name: "对象数组转逐行文本", Group: "开发工具", Icon: "对", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "每行输出一个紧凑对象。"},
	{ID: "rowunique", Name: "对象数组去重", Group: "开发工具", Icon: "对", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "按规范化键顺序和原数字写法去重。"},
	{ID: "rowdupes", Name: "重复记录位置", Group: "开发工具", Icon: "重", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "返回首次出现之后的重复行号，序号从一开始。"},
	{ID: "rowreverse", Name: "记录倒序", Group: "开发工具", Icon: "记", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "反转对象数组记录顺序。"},
	{ID: "rowcompact", Name: "移除记录空值", Group: "开发工具", Icon: "移", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "删除各对象第一层值为null的字段。"},
	{ID: "rowtrim", Name: "批量清理字符串", Group: "开发工具", Icon: "批", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "去除每行第一层字符串值两端空白。"},
	{ID: "rownumbers", Name: "数值列提取", Group: "开发工具", Icon: "数", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "逐行仅保留数值类型字段。"},
	{ID: "rowstrings", Name: "字符串列提取", Group: "开发工具", Icon: "字", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "逐行保留文本类型字段。"},
	{ID: "rowfill", Name: "补齐对象字段", Group: "开发工具", Icon: "补", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "以空值补齐缺失字段并保留对象结构。"},
	{ID: "rowsize", Name: "记录字节统计", Group: "开发工具", Icon: "记", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "返回逐行紧凑序列化后的字节数。"},
	{ID: "rowwidth", Name: "记录字段数量", Group: "开发工具", Icon: "记", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "返回各记录顶层字段数量。"},
	{ID: "rowindex", Name: "对象行号索引", Group: "开发工具", Icon: "对", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "以从一开始的行号字符串为键生成对象。"},
	{ID: "rowhash", SEO: "JSON 数组逐行摘要接口", Name: "逐行摘要", Group: "开发工具", Icon: "逐", Field: "输入由 JSON 对象组成的非空数组", Sample: "[{\"id\":1,\"city\":\"杭州\"},{\"id\":2,\"city\":\"南京\"}]", Desc: "对每行按键排序后的紧凑JSON计算SHA256摘要。"},
}

func workbenchResult(a API, q string) (any, int) {
	if q == "" || len(q) > 4096 {
		return "请输入 1 至 4096 字节", 400
	}
	switch a.Group {
	case "日期工具":
		return calendarResult(a.ID, q)
	case "文本整理":
		return wordResult(a.ID, q)
	case "开发工具":
		return rowsResult(a.ID, q)
	}
	v := parseSeries(q)
	if len(v) != 2 || v[0] < 1e-6 || v[1] < 1e-6 {
		return a.Field, 400
	}
	x, y := v[0], v[1]
	if (a.ID == "torussurface" || a.ID == "torusvolume") && x <= y {
		return "轨迹半径须大于管截面半径", 400
	}
	switch a.ID {
	case "unitcost":
		return x / y, 200
	case "bulkcost":
		return x * y, 200
	case "pricecut":
		return (x - y) / x * 100, 200
	case "markup":
		return (y - x) / x * 100, 200
	case "breakeven":
		return ceilRatio(x, y), 200
	case "daysstock":
		return floorRatio(x, y), 200
	case "stockgap":
		return math.Max(0, x-y), 200
	case "weightedtime":
		return 60 * x / y, 200
	case "speedavg":
		return x * 60 / y, 200
	case "drivingrange":
		return 100 * x / y, 200
	case "tripfuel":
		return x * y / 100, 200
	case "batterytime":
		return 60 * x / y, 200
	case "downloadtime":
		return 8 * x / y, 200
	case "videoamount":
		return x * 60 * y / 8, 200
	case "bandwidthavg":
		return x * 8000 / (60 * y), 200
	case "timelapse":
		return x / y, 200
	case "pixelcount":
		return x * y / 1e6, 200
	case "scaleprint":
		return 2.54 * x / y, 200
	case "paintneed":
		return []float64{x / y, ceilRatio(x, y)}, 200
	case "cartons":
		c := ceilRatio(x, y)
		return []float64{c, max(0, c*y-x)}, 200

	case "rectdiag":
		return math.Hypot(x, y), 200
	case "rhombus":
		return []float64{x * y / 2, 2 * math.Hypot(x, y)}, 200
	case "parallelogram":
		return x * y, 200
	case "rightin":
		return x * y / (x + y + math.Hypot(x, y)), 200
	case "rightangles":
		return []float64{math.Atan2(x, y) * 180 / math.Pi, math.Atan2(y, x) * 180 / math.Pi}, 200
	case "isosceles":
		return []float64{math.Hypot(x/2, y), x * y / 2, x + 2*math.Hypot(x/2, y)}, 200
	case "slopeangle":
		return []float64{100 * y / x, math.Atan2(y, x) * 180 / math.Pi}, 200
	case "annulus":
		return math.Pi * math.Abs(x*x-y*y), 200
	case "sector":
		return math.Pi * x * x * y / 360, 200
	case "arclen":
		return math.Pi * x * y / 180, 200
	case "arcdegree":
		return y / x * 180 / math.Pi, 200
	case "capsule":
		return math.Pi * x * x * (y + 4*x/3), 200
	case "torussurface":
		return 4 * math.Pi * math.Pi * x * y, 200
	case "torusvolume":
		return 2 * math.Pi * math.Pi * x * y * y, 200
	case "pyramid":
		return x * x * y / 3, 200
	case "pyramidsurface":
		return x*x + 2*x*math.Hypot(x/2, y), 200
	case "prism":
		return math.Sqrt(3) * x * x * y / 4, 200
	case "hexprism":
		return 1.5 * math.Sqrt(3) * x * x * y, 200
	case "ellipsoid":
		return 4 * math.Pi * x * x * y / 3, 200
	case "ellipsefocus":
		return 2 * math.Sqrt(math.Abs(x*x-y*y)), 200

	}
	return nil, 400
}
func fmtDate(d time.Time) string { return d.Format(time.DateOnly) }
func sameWeek(start, d time.Time) string {
	n := (int(d.Weekday())-int(start.Weekday())+7)%7 + (d.Day()-1)/7*7
	v := start.AddDate(0, 0, n)
	if v.Month() != start.Month() {
		return ""
	}
	return fmtDate(v)
}
func calendarResult(id, q string) (any, int) {
	d, e := time.Parse(time.DateOnly, q)
	if e != nil || d.Year() < 2 || d.Year() > 9998 {
		return "请输入有效日期", 400
	}
	start := d.AddDate(0, 0, 1-d.Day())
	end := start.AddDate(0, 1, -1)
	offset := (int(start.Weekday()) + 6) % 7
	qstart := start.AddDate(0, -int(d.Month()-1)%3, 0)
	qend := qstart.AddDate(0, 3, -1)
	wy, wn := d.ISOWeek()
	weekends, yearEnds := 0, 0
	if id == "yearweekends" || id == "monthweekends" {
		for v := time.Date(d.Year(), 1, 1, 0, 0, 0, 0, time.UTC); v.Year() == d.Year(); v = v.AddDate(0, 0, 1) {
			if v.Weekday() == time.Saturday || v.Weekday() == time.Sunday {
				yearEnds++
				if v.Month() == d.Month() {
					weekends++
				}
			}
		}
	}
	switch id {
	case "monthstart":
		return fmtDate(start), 200
	case "monthend":
		return fmtDate(end), 200
	case "monthmid":
		return fmtDate(start.AddDate(0, 0, (end.Day()-1)/2)), 200
	case "monthpassed":
		return d.Day() - 1, 200
	case "monthordinal":
		return (offset+d.Day()-1)/7 + 1, 200
	case "monthweekends":
		return weekends, 200
	case "firstmonday":
		return fmtDate(start.AddDate(0, 0, (7-offset)%7)), 200
	case "lastfriday":
		return fmtDate(end.AddDate(0, 0, -(int(end.Weekday())+2)%7)), 200
	case "prevweekday":
		return sameWeek(start.AddDate(0, -1, 0), d), 200
	case "nextweekday":
		return sameWeek(start.AddDate(0, 1, 0), d), 200
	case "quarterleft":
		return int(qend.Sub(d).Hours() / 24), 200
	case "quarterdays":
		return int(qend.Sub(qstart).Hours()/24) + 1, 200
	case "quarterprogress":
		return 100 * (d.Sub(qstart).Hours() + 24) / (qend.Sub(qstart).Hours() + 24), 200
	case "yearweeks":
		return d.YearDay() / 7, 200
	case "yearweekends":
		return yearEnds, 200
	case "yeardays":
		return time.Date(d.Year(), 12, 31, 0, 0, 0, 0, time.UTC).YearDay(), 200
	case "decaderange":
		return []int{d.Year() / 10 * 10, d.Year()/10*10 + 9}, 200
	case "centurynum":
		return (d.Year()-1)/100 + 1, 200
	case "bjdayunix":
		return []int64{d.Unix() - 28800, d.Unix() + 57600}, 200
	case "isoweekkey":
		return fmt.Sprintf("%04d-W%02d", wy, wn), 200
	}
	return nil, 400
}
func pickRunes(q string, keep func(rune) bool) string {
	return strings.Map(func(r rune) rune {
		if keep(r) {
			return r
		}
		return -1
	}, q)
}
func wordResult(id, q string) (any, int) {
	words := strings.Fields(q)
	needWords := id != "tabs2spaces" && id != "unixlines" && id != "windowslines" && id != "asciionly" && id != "charoffset"
	if len(words) == 0 && (needWords || q == "") {
		return "请输入非空白文本", 400
	}
	sizes := []int{}
	unique, pairs := []string{}, []string{}
	seen := map[string]bool{}
	var longest, shortest string
	if len(words) > 0 {
		longest, shortest = words[0], words[0]
	}
	hi, lo := 0, len(q)+1
	for i, w := range words {
		n := len([]rune(w))
		sizes = append(sizes, n)
		if n > hi {
			hi = n
			longest = w
		}
		if n < lo {
			lo = n
			shortest = w
		}
		if !seen[w] {
			unique = append(unique, w)
			seen[w] = true
		}
		if i > 0 {
			pairs = append(pairs, words[i-1]+" "+w)
		}
	}
	reversed := slices.Clone(words)
	slices.Reverse(reversed)
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(q, "\r\n", "\n"), "\r", "\n"), "\n")
	var left, right, paragraphs, para []string
	for _, line := range lines {
		left = append(left, strings.TrimLeftFunc(line, unicode.IsSpace))
		right = append(right, strings.TrimRightFunc(line, unicode.IsSpace))
		if strings.TrimSpace(line) != "" {
			para = append(para, line)
		} else if len(para) > 0 {
			paragraphs = append(paragraphs, strings.Join(para, "\n"))
			para = nil
		}
	}
	if len(para) > 0 {
		paragraphs = append(paragraphs, strings.Join(para, "\n"))
	}
	var offsets []int
	for i := range q {
		offsets = append(offsets, i)
	}
	switch id {
	case "wordslist":
		return words, 200
	case "wordlength":
		return sizes, 200
	case "wordunique":
		return unique, 200
	case "wordpairs":
		return pairs, 200
	case "wordreverse":
		return strings.Join(reversed, " "), 200
	case "wordlong":
		return longest, 200
	case "wordshort":
		return shortest, 200
	case "letteronly":
		return pickRunes(q, unicode.IsLetter), 200
	case "digitsonly":
		return pickRunes(q, unicode.IsDigit), 200
	case "symbolonly":
		return pickRunes(q, unicode.IsSymbol), 200
	case "punctonly":
		return pickRunes(q, unicode.IsPunct), 200
	case "asciionly":
		return pickRunes(q, func(r rune) bool { return r >= 32 && r <= 126 }), 200
	case "nonascii":
		return pickRunes(q, func(r rune) bool { return r > 127 }), 200
	case "trimrightlines":
		return strings.Join(right, "\n"), 200
	case "trimleftlines":
		return strings.Join(left, "\n"), 200
	case "paragraphs":
		return paragraphs, 200
	case "tabs2spaces":
		return strings.ReplaceAll(q, "\t", "    "), 200
	case "windowslines":
		return strings.Join(lines, "\r\n"), 200
	case "unixlines":
		return strings.Join(lines, "\n"), 200
	case "charoffset":
		return offsets, 200
	}
	return nil, 400
}
func rowsResult(id, q string) (any, int) {
	type row = map[string]any
	var rows []row
	dec := json.NewDecoder(strings.NewReader(q))
	dec.UseNumber()
	if !json.Valid([]byte(q)) || dec.Decode(&rows) != nil || len(rows) == 0 {
		return "请输入非空 JSON 对象数组", 400
	}
	counts := map[string]int{}
	keys, common := []string{}, []string{}
	for _, r := range rows {
		if r == nil {
			return "各行必须为对象", 400
		}
		for k := range r {
			if counts[k] == 0 {
				keys = append(keys, k)
			}
			counts[k]++
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		if counts[k] == len(rows) {
			common = append(common, k)
		}
	}
	n := len(rows)
	if n*len(keys) > 4096 {
		return "行数与字段总数乘积不得超过4096", 400
	}
	types := map[string]map[string]int{}
	cols := map[string][]any{}
	header := []any{}
	for _, k := range keys {
		types[k] = map[string]int{}
		header = append(header, k)
	}
	matrix := [][]any{header}
	missing := make([][]string, n)
	encoded, hashes := []string{}, []string{}
	seen := map[string]bool{}
	distinct := []row{}
	dupes := []int{}
	indexed := row{}
	sizes, widths := []int{}, []int{}
	var compact, trimmed, numbers, texts, filled []row
	for i, r := range rows {
		b, e := marshalPlain(r)
		if e != nil {
			return "无法序列化记录", 400
		}
		s := string(b)
		encoded = append(encoded, s)
		if id == "rowhash" {
			hashes = append(hashes, fmt.Sprintf("%x", sha256.Sum256(b)))
		}
		if seen[s] {
			dupes = append(dupes, i+1)
		} else {
			distinct = append(distinct, r)
			seen[s] = true
		}
		sizes = append(sizes, len(b))
		widths = append(widths, len(r))
		indexed[strconv.Itoa(i+1)] = r
		c, tr, num, txt, f := row{}, row{}, row{}, row{}, row{}
		line := []any{}
		missing[i] = []string{}
		for _, k := range keys {
			v, ok := r[k]
			f[k] = v
			line = append(line, v)
			cols[k] = append(cols[k], v)
			if !ok {
				missing[i] = append(missing[i], k)
				continue
			}
			if v != nil {
				c[k] = v
			}
			tr[k] = v
			kind := "null"
			switch x := v.(type) {
			case string:
				kind = "string"
				txt[k] = x
				tr[k] = strings.TrimSpace(x)
			case json.Number:
				kind = "number"
				num[k] = x
			case bool:
				kind = "boolean"
			case []any:
				kind = "array"
			case map[string]any:
				kind = "object"
			}
			types[k][kind]++
		}
		compact = append(compact, c)
		trimmed = append(trimmed, tr)
		numbers = append(numbers, num)
		texts = append(texts, txt)
		filled = append(filled, f)
		matrix = append(matrix, line)
	}
	reversed := slices.Clone(rows)
	slices.Reverse(reversed)
	switch id {
	case "rowkeys":
		return keys, 200
	case "rowcommon":
		return common, 200
	case "rowmissing":
		return missing, 200
	case "rowcounts":
		return counts, 200
	case "rowtypes":
		return types, 200
	case "rowcolumns":
		return cols, 200
	case "rowmatrix":
		return matrix, 200
	case "rowplain":
		return strings.Join(encoded, "\n"), 200
	case "rowunique":
		return distinct, 200
	case "rowdupes":
		return dupes, 200
	case "rowreverse":
		return reversed, 200
	case "rowcompact":
		return compact, 200
	case "rowtrim":
		return trimmed, 200
	case "rownumbers":
		return numbers, 200
	case "rowstrings":
		return texts, 200
	case "rowfill":
		return filled, 200
	case "rowsize":
		return sizes, 200
	case "rowwidth":
		return widths, 200
	case "rowindex":
		return indexed, 200
	case "rowhash":
		return hashes, 200
	}
	return nil, 400
}

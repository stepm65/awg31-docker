# Parses the commands of our scripts one by one; every command sits inside :if (false) and never runs
{
:local bad 0
:local num 0
:local useA true
:local useB true
:put ("syntax test 3, RouterOS " . [/system/resource/get version])
:for part from=1 to=4 do={
  :local res [/tool/fetch url=("https://raw.githubusercontent.com/stepm65/awg31-docker/fab9142291c2b28135a22cb71021f45a9d950554/ros-syntax-" . $part . ".txt") output=user as-value]
  :local txt ($res->"data")
  :local pos [:find $txt "\n"]
  :while ([:typeof $pos] = "num") do={
    :local cmd (":if (false) do={ " . [:pick $txt 0 $pos] . " }")
    :set txt [:pick $txt ($pos + 1) [:len $txt]]
    :set num ($num + 1)
    :local kind "error"
    :local note ""
    :local badA true
    :local badB true
    :do {
      :local parsed [:parse $cmd]
      :set kind [:typeof $parsed]
      :if ($kind = "code") do={ :set badA false }
      :do { :set note [:pick [:tostr $parsed] 0 60] } on-error={}
      :foreach sign in={"syntax error"; "expected "; "bad command"} do={ :if ([:typeof [:find $note $sign]] = "num") do={ :set badA true } }
      $parsed
      :set badB false
    } on-error={}
    :if ($num = 1) do={ :if ($badA) do={ :set useA false }; :if ($badB) do={ :set useB false } }
    :if ($num = 2) do={ :if (!$badA) do={ :set useA false }; :if (!$badB) do={ :set useB false } }
    :if ($num <= 20) do={ :put ("probe " . $num . " A=" . $badA . " B=" . $badB . " " . $kind . " " . $note) }
    :if (($useA && $badA) || ($useB && $badB)) do={ :set bad ($bad + 1); :put ("BAD " . $num) }
    :set pos [:find $txt "\n"]
  }
}
/tool/fetch url="https://raw.githubusercontent.com/stepm65/awg31-docker/fab9142291c2b28135a22cb71021f45a9d950554/ros-probe.rsc" dst-path=ros-probe.rsc
:local res2 [/tool/fetch url="https://raw.githubusercontent.com/stepm65/awg31-docker/fab9142291c2b28135a22cb71021f45a9d950554/ros-args.txt" output=user as-value]
:local rest ($res2->"data")
:local cut [:find $rest "\n"]
:local nargs 0
:local miss 0
:while ([:typeof $cut] = "num") do={
  :local line [:pick $rest 0 $cut]
  :set rest [:pick $rest ($cut + 1) [:len $rest]]
  :local gap [:find $line " "]
  :local where [:pick $line 0 $gap]
  :local names ","
  :do {
    :foreach item in=[/console/inspect request=child path=[:toarray $where] as-value] do={ :set names ($names . ($item->"name") . ",") }
  } on-error={ :put ("NO INSPECT " . $where) }
  :foreach arg in=[:toarray [:pick $line ($gap + 1) [:len $line]]] do={
    :set nargs ($nargs + 1)
    :if ([:typeof [:find $names ("," . $arg . ",")]] != "num") do={ :set miss ($miss + 1); :put ("NO ARG " . $where . " " . $arg) }
  }
  :if ($where = "interface,veth,set") do={ :put ("veth: " . $names) }
  :set cut [:find $rest "\n"]
}
:put ("arguments " . $nargs . ", missing " . $miss . " (1 is a planted one)")
:put ("tested " . $num . " of 1343, bad " . $bad . ", method A " . $useA . ", method B " . $useB)
}

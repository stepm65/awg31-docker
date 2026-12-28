:if (false) do={ :put "x" }
:if (false) do={ :put (1 +  }
:if (false) do={ /interface/veth/set [find name="x"] gateway6="" }
:if (false) do={ /interface/veth/set [find name="x"] gateway6=:: }
:if (false) do={ /interface/veth/set [find name="x"] !gateway6 }
:if (false) do={ /interface/veth/unset [find name="x"] gateway6 }
:if (false) do={ /no/such/menu/print }
:if (false) do={ /interface/veth/set [find name="x"] no-such-field=1 }
:if (false) do={ /ip/firewall/mangle/set [find comment="x"] !in-interface-list }
:if (false) do={ /ip/firewall/mangle/set [find comment="x"] in-interface-list="" }
:if (false) do={ /ip/firewall/mangle/unset [find comment="x"] in-interface-list }
:if (false) do={ /import x.rsc verbose=yes dry-run }
:if (false) do={ :local f do={}; $f 1 "a=\"x\" b" }
:if (false) do={ :local f do={}; $f "a=\"x\" b" }
:if (false) do={ :local f do={}; $f 1 "a x b" }
:if (false) do={ :local f do={}; $f 1 "a \"x\" b" }
:if (false) do={ :local f do={}; $f 1 ("a=\"x\" b") }
:if (false) do={ :local f do={}; $f 1 "a=x b" }
:if (false) do={ :local f do={}; :put [$f 1 "a=\"x\" b"] }
:if (false) do={ :put "[find name=\"x\"] b" }
